// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import (
	"context"
	"fmt"
	"os"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/server"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// RateLimitServiceParams contains the parameters for creating a RateLimitService.
type RateLimitServiceParams struct {
	// Server is the composite gRPC+HTTP server.
	Server *server.Server

	// Config is a pre-built config proto (takes priority).
	Config *services_pb.RateLimitConfig

	// ConfigFile is a path to a protojson config file.
	ConfigFile string

	// ConfigJSON is an inline protojson config string.
	ConfigJSON string

	// Store is the bucket store to use. Defaults to MemoryBucketStore.
	Store BucketStore
}

// RateLimitService implements the RateLimitService gRPC server.
type RateLimitService struct {
	services_pb.UnimplementedRateLimitServiceServer
	config   *services_pb.RateLimitConfig
	store    BucketStore
	grpcAddr string
	log      *zap.SugaredLogger
}

// NewRateLimitService creates a new rate limit service.
func NewRateLimitService(params RateLimitServiceParams) (*RateLimitService, error) {
	cfg := params.Config
	if cfg == nil {
		var err error
		cfg, err = loadConfig(params.ConfigFile, params.ConfigJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to load rate limit config: %w", err)
		}
	}

	store := params.Store
	if store == nil {
		store = NewMemoryBucketStore()
	}

	svc := &RateLimitService{
		config: cfg,
		store:  store,
		log:    logger.S(),
	}

	// Register gRPC service
	if params.Server != nil && params.Server.GRPCServer != nil {
		services_pb.RegisterRateLimitServiceServer(params.Server.GRPCServer, svc)
	}

	// Register HTTP gateway routes
	if params.Server != nil && params.Server.HTTPRouter != nil {
		svc.grpcAddr = params.Server.Addr()
		svc.registerHTTPRoutes(params.Server.HTTPRouter)
	}

	return svc, nil
}

// registerHTTPRoutes wires the HTTP router to the generated grpc-gateway handlers.
func (s *RateLimitService) registerHTTPRoutes(router *mux.Router) {
	if s.grpcAddr == "" {
		return
	}

	gwMux := runtime.NewServeMux(runtime.WithMarshalerOption(runtime.MIMEWildcard, &runtime.JSONPb{
		MarshalOptions:   protojson.MarshalOptions{EmitUnpopulated: true},
		UnmarshalOptions: protojson.UnmarshalOptions{DiscardUnknown: true},
	}))

	dialOpts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	_ = services_pb.RegisterRateLimitServiceHandlerFromEndpoint(context.Background(), gwMux, s.grpcAddr, dialOpts)

	router.PathPrefix("/").Handler(gwMux)
}

// Allow checks whether an operation is allowed under the rate limit.
func (s *RateLimitService) Allow(ctx context.Context, req *services_pb.AllowRequest) (*services_pb.AllowResponse, error) {
	orgID, err := auth.ResolveOrgID(ctx, req.GetOrgId())
	resource := req.GetResource()
	tokens := int32(1)
	if req.GetTokens() > 0 {
		tokens = req.GetTokens()
	}

	if err != nil {
		return nil, err
	}
	if resource == "" {
		return nil, status.Errorf(codes.InvalidArgument, "resource is required")
	}

	// Resolve resource rate limit from config
	rl := s.resolveResourceLimit(orgID, resource)
	if rl == nil {
		// No config for this resource — fail open
		return &services_pb.AllowResponse{Allowed: true, Remaining: -1}, nil
	}

	key := orgID + "/" + resource
	bucket := s.store.GetOrCreate(key, rl.GetMaxTokens(), rl.GetRefillPerSecond())

	allowed, remaining, retryAfter := bucket.TryConsume(float64(tokens))

	resp := &services_pb.AllowResponse{
		Allowed:   allowed,
		Remaining: remaining,
	}
	if !allowed {
		resp.RetryAfterSeconds = retryAfter.Seconds()
	}
	return resp, nil
}

// CheckQuota checks whether a resource is within its configured quota.
func (s *RateLimitService) CheckQuota(ctx context.Context, req *services_pb.CheckQuotaRequest) (*services_pb.CheckQuotaResponse, error) {
	orgID, err := auth.ResolveOrgID(ctx, req.GetOrgId())
	resource := req.GetResource()

	if err != nil {
		return nil, err
	}
	if resource == "" {
		return nil, status.Errorf(codes.InvalidArgument, "resource is required")
	}

	quota := s.resolveQuota(orgID, resource)
	if quota == nil {
		// No quota config — fail open
		return &services_pb.CheckQuotaResponse{Allowed: true, MaxCount: -1, CurrentCount: req.GetCurrentCount()}, nil
	}

	return &services_pb.CheckQuotaResponse{
		Allowed:      req.GetCurrentCount() < quota.GetMaxCount(),
		MaxCount:     quota.GetMaxCount(),
		CurrentCount: req.GetCurrentCount(),
	}, nil
}

// GetUsage returns current rate limit usage for an org.
func (s *RateLimitService) GetUsage(ctx context.Context, req *services_pb.GetUsageRequest) (*services_pb.GetUsageResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	orgID, err := auth.ResolveOrgID(ctx, req.GetOrgId())
	if err != nil {
		return nil, err
	}

	tier := s.resolveTier(orgID)
	tierLimits := s.config.GetTiers()[tier]
	if tierLimits == nil {
		return &services_pb.GetUsageResponse{
			Resources: map[string]*services_pb.ResourceUsage{},
			Quotas:    map[string]*services_pb.QuotaUsage{},
		}, nil
	}

	resources := make(map[string]*services_pb.ResourceUsage)
	for resourceName, rl := range tierLimits.GetResources() {
		key := orgID + "/" + resourceName
		bucket := s.store.GetOrCreate(key, rl.GetMaxTokens(), rl.GetRefillPerSecond())
		remaining, max, rate := bucket.Snapshot()
		resources[resourceName] = &services_pb.ResourceUsage{
			Remaining:       remaining,
			MaxTokens:       max,
			RefillPerSecond: rate,
		}
	}

	quotas := make(map[string]*services_pb.QuotaUsage)
	for resourceName, q := range tierLimits.GetQuotas() {
		quotas[resourceName] = &services_pb.QuotaUsage{
			MaxCount: q.GetMaxCount(),
		}
	}

	return &services_pb.GetUsageResponse{Resources: resources, Quotas: quotas}, nil
}

// resolveTier returns the tier name for an org.
func (s *RateLimitService) resolveTier(orgID string) string {
	if s.config == nil {
		return ""
	}
	if tier, ok := s.config.GetOrgTiers()[orgID]; ok {
		return tier
	}
	return s.config.GetDefaultTier()
}

// resolveResourceLimit returns the ResourceRateLimit for an org+resource, or nil.
func (s *RateLimitService) resolveResourceLimit(orgID, resource string) *services_pb.ResourceRateLimit {
	if s.config == nil {
		return nil
	}
	tier := s.resolveTier(orgID)
	tierLimits, ok := s.config.GetTiers()[tier]
	if !ok {
		return nil
	}
	return tierLimits.GetResources()[resource]
}

// resolveQuota returns the ResourceQuota for an org+resource, or nil.
func (s *RateLimitService) resolveQuota(orgID, resource string) *services_pb.ResourceQuota {
	if s.config == nil {
		return nil
	}
	tier := s.resolveTier(orgID)
	tierLimits, ok := s.config.GetTiers()[tier]
	if !ok {
		return nil
	}
	return tierLimits.GetQuotas()[resource]
}

// loadConfig loads a RateLimitConfig from file or inline JSON.
func loadConfig(configFile, configJSON string) (*services_pb.RateLimitConfig, error) {
	var data []byte
	if configFile != "" {
		var err error
		data, err = os.ReadFile(configFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	} else if configJSON != "" {
		data = []byte(configJSON)
	} else {
		// No config — service will fail-open for all requests
		return &services_pb.RateLimitConfig{}, nil
	}

	cfg := &services_pb.RateLimitConfig{}
	if err := protojson.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return cfg, nil
}
