// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/triggers/cron"
	"github.com/wolveflake/wolveflow/go/triggers/webhook"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerServiceParams contains the parameters for creating a TriggerService.
type TriggerServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register services on.
	Server *server.Server

	// SkipHTTPRegistration skips HTTP route registration.
	SkipHTTPRegistration bool

	// TriggerStore for persisting trigger configurations.
	TriggerStore TriggerStore

	// FrontendClient for triggering workflows (gRPC client).
	FrontendClient services_pb.FrontendServiceClient

	// IdGeneratorStore for generating unique IDs.
	IdGeneratorStore services_pb.IdGeneratorServiceClient

	// SecretStore persists and resolves secret values.
	SecretStore services_pb.SecretServiceClient

	// RateLimitClient for webhook rate limiting (optional).
	RateLimitClient services_pb.RateLimitServiceClient

	// CronScheduler for cron trigger support (optional).
	CronScheduler *cron.CronTriggerScheduler

	// ExternalBaseURL is the external base URL for webhook endpoints.
	// Example: "https://api.example.com" or "http://localhost:8080"
	// If not set, webhook URLs will be constructed from the server's HTTP address.
	ExternalBaseURL string

	// InitialTriggers are pre-defined triggers to create at startup.
	// These will be created if they don't exist, or updated if they do.
	// Triggers are matched by trigger_id for upsert behavior.
	InitialTriggers []*triggers_pb.Trigger
}

// TriggerService manages trigger configurations and executions.
type TriggerService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// gRPC service implementation
	triggerServer *triggerServer

	// Dependencies
	triggerStore     TriggerStore
	frontendClient   services_pb.FrontendServiceClient
	idGeneratorStore services_pb.IdGeneratorServiceClient
	secretStore      services_pb.SecretServiceClient
	rateLimitClient  services_pb.RateLimitServiceClient
	cronScheduler    *cron.CronTriggerScheduler

	// Executor for running triggers
	executor *TriggerExecutor

	grpcAddr        string
	httpAddr        string
	externalBaseURL string
	log             *zap.SugaredLogger
}

// NewTriggerService creates and registers the trigger service.
func NewTriggerService(ctx context.Context, params TriggerServiceParams) (*TriggerService, error) {
	serviceCtx, cancel := context.WithCancel(ctx)

	service := &TriggerService{
		ctx:              serviceCtx,
		ctxCancel:        cancel,
		triggerStore:     params.TriggerStore,
		frontendClient:   params.FrontendClient,
		idGeneratorStore: params.IdGeneratorStore,
		secretStore:      params.SecretStore,
		rateLimitClient:  params.RateLimitClient,
		cronScheduler:    params.CronScheduler,
		log:              logger.S(),
	}

	// Use default memory store if not provided
	if service.triggerStore == nil {
		service.triggerStore = NewMemoryTriggerStore()
	}

	// Create executor
	service.executor = NewTriggerExecutor(
		service.frontendClient,
		service.idGeneratorStore,
		service.triggerStore,
		service.log,
	)

	// Create gRPC server implementation
	service.triggerServer = newTriggerServer(service)

	// Register gRPC services
	if params.Server != nil && params.Server.GRPCServer != nil {
		service.registerServices(params.Server.GRPCServer)
	}

	// Register HTTP routes
	if params.Server != nil && params.Server.HTTPRouter != nil && !params.SkipHTTPRegistration {
		service.grpcAddr = params.Server.Addr()
		service.httpAddr = params.Server.HttpAddrPort()
		service.externalBaseURL = params.ExternalBaseURL
		service.registerHTTPRoutes(params.Server.HTTPRouter)
	}

	// Initialize pre-defined triggers from config
	if len(params.InitialTriggers) > 0 {
		if err := service.initializeConfiguredTriggers(params.InitialTriggers); err != nil {
			service.log.Warnw("Failed to initialize some configured triggers", "error", err)
		}
	}

	// Initialize cron scheduler with existing triggers
	if service.cronScheduler != nil {
		service.cronScheduler.SetCallback(service.executeCronTrigger)
		if err := service.initializeCronTriggers(); err != nil {
			// The trigger store is usually a durable store, which can
			// be briefly unavailable when both restart together. Giving up
			// here leaves every cron trigger unscheduled until the next pod
			// restart, so keep retrying in the background.
			service.log.Errorw("Failed to load cron triggers; retrying in background", "error", err)
			go service.retryInitializeCronTriggers(cronInitRetryInitialDelay, cronInitRetryMaxDelay)
		}
	}

	service.log.Info("Trigger service initialized")

	return service, nil
}

// registerServices registers gRPC services.
func (s *TriggerService) registerServices(grpcServer *grpc.Server) {
	triggers_pb.RegisterTriggerServiceServer(grpcServer, s.triggerServer)
	s.log.Info("Registered TriggerService gRPC server")
}

// registerHTTPRoutes registers HTTP routes via gRPC gateway.
func (s *TriggerService) registerHTTPRoutes(router *mux.Router) {
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if s.grpcAddr == "" {
		return
	}

	marshaler := &runtime.JSONPb{
		MarshalOptions: protojson.MarshalOptions{
			EmitUnpopulated: true,
		},
		UnmarshalOptions: protojson.UnmarshalOptions{
			DiscardUnknown: true,
		},
	}
	gwMux := runtime.NewServeMux(runtime.WithMarshalerOption(runtime.MIMEWildcard, marshaler))

	dialOpts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	_ = triggers_pb.RegisterTriggerServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register WebhookHandler for direct webhook processing (bypasses gRPC-gateway).
	// This handles challenge verification, HMAC validation, and payload parsing
	// which gRPC-gateway can't do (it would just forward the raw body as JSON).
	wh := s.NewWebhookHandler()

	// Custom url_path: /v1/hooks/{org_id}/{path...}
	// Looks up the trigger by matching org + custom path against the store.
	router.PathPrefix("/v1/hooks/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		triggerID := s.resolveTriggerIDByPath(r.URL.Path)
		if triggerID == "" {
			http.Error(w, "Trigger not found for path", http.StatusNotFound)
			return
		}
		// Extract org_id from URL path (/v1/hooks/{org_id}/...) and inject as gRPC metadata
		// so the trigger store can scope the lookup to the correct tenant.
		pathAfterHooks := strings.TrimPrefix(r.URL.Path, "/v1/hooks/")
		if idx := strings.Index(pathAfterHooks, "/"); idx > 0 {
			orgID := pathAfterHooks[:idx]
			md := metadata.Pairs(auth.HeaderOrgID, orgID, auth.HeaderUserID, "")
			ctx := metadata.NewIncomingContext(r.Context(), md)
			r = r.WithContext(ctx)
		}
		wh.HandleWebhook(w, r, triggerID)
	})

	// Register gRPC-gateway routes for trigger CRUD (but not webhooks — handled above)
	router.PathPrefix("/v1/triggers").Handler(gwMux)

	s.log.Info("Registered TriggerService HTTP routes (webhooks + gRPC-gateway)")
}

// initializeCronTriggers loads existing cron triggers and schedules them.
func (s *TriggerService) initializeCronTriggers() error {
	if s.cronScheduler == nil || s.triggerStore == nil {
		return nil
	}

	// Startup runs with no tenant context, and cron triggers span every org:
	// use the cross-tenant listing so schedules survive pod restarts.
	triggers, err := s.triggerStore.ListAllTriggers(s.ctx, &TriggerFilter{
		Type:   triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
	})
	if err != nil {
		return err
	}

	// A trigger that is already scheduled was added by the create/update API
	// path while this load was pending or retrying; that copy is at least as
	// fresh as the listing, so keep it.
	scheduled := make(map[string]bool)
	for _, id := range s.cronScheduler.GetScheduledTriggerIDs() {
		scheduled[id] = true
	}

	for _, trigger := range triggers {
		if scheduled[trigger.GetTriggerId()] {
			continue
		}
		if err := s.cronScheduler.AddTrigger(trigger); err != nil {
			s.log.Warnw("Failed to schedule cron trigger",
				"trigger_id", trigger.GetTriggerId(),
				"error", err)
		}
	}

	s.log.Infow("Initialized cron triggers", "count", len(triggers))
	return nil
}

const (
	cronInitRetryInitialDelay = time.Second
	cronInitRetryMaxDelay     = time.Minute
)

// retryInitializeCronTriggers retries initializeCronTriggers with exponential
// backoff, capped at maxDelay, until it succeeds or the service is closed.
func (s *TriggerService) retryInitializeCronTriggers(initialDelay, maxDelay time.Duration) {
	delay := initialDelay
	for attempt := 1; ; attempt++ {
		timer := time.NewTimer(delay)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		err := s.initializeCronTriggers()
		if err == nil {
			s.log.Infow("Loaded cron triggers after retry", "attempts", attempt)
			return
		}
		s.log.Warnw("Retrying cron trigger load", "attempt", attempt, "next_delay", delay, "error", err)

		delay *= 2
		if delay > maxDelay {
			delay = maxDelay
		}
	}
}

// initializeConfiguredTriggers creates or updates pre-defined triggers from config.
func (s *TriggerService) initializeConfiguredTriggers(triggers []*triggers_pb.Trigger) error {
	if s.triggerStore == nil {
		return nil
	}

	var created, updated int
	for _, trigger := range triggers {
		if trigger.GetTriggerId() == "" {
			s.log.Warnw("Skipping trigger with empty ID", "name", trigger.GetName())
			continue
		}

		// Check if trigger already exists
		existing, err := s.triggerStore.GetTrigger(s.ctx, trigger.GetTriggerId())
		if err == nil && existing != nil {
			// Update existing trigger
			_, err = s.triggerStore.UpdateTrigger(s.ctx, trigger)
			if err != nil {
				s.log.Warnw("Failed to update configured trigger",
					"trigger_id", trigger.GetTriggerId(),
					"error", err)
				continue
			}
			updated++
			s.log.Infow("Updated configured trigger",
				"trigger_id", trigger.GetTriggerId(),
				"name", trigger.GetName())
		} else {
			// Create new trigger
			_, err = s.triggerStore.CreateTrigger(s.ctx, trigger)
			if err != nil {
				s.log.Warnw("Failed to create configured trigger",
					"trigger_id", trigger.GetTriggerId(),
					"error", err)
				continue
			}
			created++
			s.log.Infow("Created configured trigger",
				"trigger_id", trigger.GetTriggerId(),
				"name", trigger.GetName())
		}
	}

	s.log.Infow("Initialized configured triggers", "created", created, "updated", updated)
	return nil
}

// executeCronTrigger is called when a cron trigger fires.
func (s *TriggerService) executeCronTrigger(ctx context.Context, trigger *triggers_pb.Trigger) error {
	payload := map[string]interface{}{
		"trigger_type": "cron",
		"trigger_id":   trigger.GetTriggerId(),
		"trigger_name": trigger.GetName(),
	}

	// The scheduler fires with a bare context; attach the trigger's stored
	// tenant so downstream services (via ForwardTenantInterceptor) can
	// authenticate the run, mirroring the webhook path.
	if orgID := trigger.GetTenant().GetOrgId(); orgID != "" {
		md := metadata.Pairs(
			auth.HeaderOrgID, orgID,
			auth.HeaderUserID, trigger.GetTenant().GetUserId(),
		)
		ctx = metadata.NewIncomingContext(ctx, md)
	}

	_, err := s.executor.Execute(ctx, trigger, payload)
	return err
}

// TriggerWorkflow executes a trigger and starts a workflow.
func (s *TriggerService) TriggerWorkflow(ctx context.Context, trigger *triggers_pb.Trigger, payload map[string]interface{}) (*triggers_pb.TriggerExecution, error) {
	return s.executor.Execute(ctx, trigger, payload)
}

// GetTriggerStore returns the trigger store.
func (s *TriggerService) GetTriggerStore() TriggerStore {
	return s.triggerStore
}

// GetCronScheduler returns the cron scheduler.
func (s *TriggerService) GetCronScheduler() *cron.CronTriggerScheduler {
	return s.cronScheduler
}

// NewWebhookHandler creates a WebhookHandler wired to this service's trigger store and executor.
func (s *TriggerService) NewWebhookHandler() *webhook.WebhookHandler {
	var rl webhook.RateLimiter
	if s.rateLimitClient != nil {
		rl = &rateLimitAdapter{client: s.rateLimitClient}
	}
	return webhook.NewWebhookHandler(
		&triggerStoreGetter{store: s.triggerStore},
		&triggerServiceExecutor{service: s},
		newTriggerSecretResolver(s.secretStore),
		rl,
	)
}

// resolveTriggerIDByPath finds the trigger ID for a custom URL path like /v1/hooks/{org_id}/{path}.
// Delegates to the store's TriggerPathResolver to avoid creating fake tenant contexts.
func (s *TriggerService) resolveTriggerIDByPath(requestPath string) string {
	if s.triggerStore == nil {
		return ""
	}

	resolver, ok := s.triggerStore.(TriggerPathResolver)
	if !ok {
		return ""
	}

	return resolver.ResolveTriggerByPath(requestPath)
}

// rateLimitAdapter adapts RateLimitServiceClient to webhook.RateLimiter.
type rateLimitAdapter struct {
	client services_pb.RateLimitServiceClient
}

func (a *rateLimitAdapter) Allow(ctx context.Context, orgID, resource string, tokens int32) (bool, error) {
	incomingMD, _ := metadata.FromIncomingContext(ctx)
	pairs := []string{auth.HeaderOrgID, orgID}
	if incomingMD != nil {
		if values := incomingMD.Get(auth.HeaderUserID); len(values) > 0 && values[0] != "" {
			userID := values[0]
			pairs = append(pairs, auth.HeaderUserID, userID)
		}
		if values := incomingMD.Get(auth.HeaderOrgRole); len(values) > 0 {
			role := auth.NormalizeOrgRole(values[0])
			if role != "" {
				pairs = append(pairs, auth.HeaderOrgRole, role)
			}
		}
	}
	tenantCtx := metadata.NewIncomingContext(ctx, metadata.Pairs(pairs...))

	resp, err := a.client.Allow(tenantCtx, &services_pb.AllowRequest{
		OrgId:    orgID,
		Resource: resource,
		Tokens:   tokens,
	})
	if err != nil {
		return true, err // fail open
	}
	return resp.GetAllowed(), nil
}

// triggerStoreGetter adapts TriggerStore to webhook.TriggerGetter.
// The request context carries tenant metadata injected by the /v1/hooks/ handler.
type triggerStoreGetter struct{ store TriggerStore }

func (a *triggerStoreGetter) GetTrigger(ctx context.Context, id string) (*triggers_pb.Trigger, error) {
	return a.store.GetTrigger(ctx, id)
}

// triggerServiceExecutor adapts TriggerService.TriggerWorkflow to webhook.TriggerExecutor.
// Reconstructs tenant context from the trigger's embedded tenant info.
type triggerServiceExecutor struct{ service *TriggerService }

func (a *triggerServiceExecutor) Execute(t *triggers_pb.Trigger, p map[string]interface{}) (*triggers_pb.TriggerExecution, error) {
	ctx := context.Background()
	if tenant := t.GetTenant(); tenant != nil && tenant.OrgId != "" {
		md := metadata.Pairs(auth.HeaderOrgID, tenant.OrgId, auth.HeaderUserID, tenant.UserId)
		ctx = metadata.NewIncomingContext(ctx, md)
	}
	return a.service.TriggerWorkflow(ctx, t, p)
}

// Close shuts down the trigger service.
func (s *TriggerService) Close() error {
	s.log.Info("Shutting down trigger service")
	s.ctxCancel()

	if s.cronScheduler != nil {
		s.cronScheduler.Stop()
	}

	s.log.Info("Trigger service shut down successfully")
	return nil
}
