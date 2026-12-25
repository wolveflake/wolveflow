// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/safehttp"
	"github.com/wolveflake/wolveflow/go/common/secret"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/integrations"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// StateEnginePicker resolves a StateEngineServiceClient for a given
// workflow_id so event-state updates land on the shard that owns the
// workflow.
type StateEnginePicker func(workflowID string) services_pb.StateEngineServiceClient

// StateEnginePickerFromClient returns a picker that ignores the key and
// always returns c — convenient for tests or single-shard deployments.
func StateEnginePickerFromClient(c services_pb.StateEngineServiceClient) StateEnginePicker {
	return func(string) services_pb.StateEngineServiceClient { return c }
}

// EventProcessorServiceParams contains the parameters for creating an EventProcessorService
type EventProcessorServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register services on
	Server *server.Server

	// SkipHTTPRegistration skips HTTP route registration (useful when another service handles it)
	SkipHTTPRegistration bool

	// WorkflowStateStore provides access to workflow state
	WorkflowStateStore services_pb.WorkflowStateServiceClient

	// ConfigurationStore provides access to workflow configurations
	ConfigurationStore services_pb.ConfigurationServiceClient

	// EventStore provides access to event storage
	EventStore services_pb.EventServiceClient

	// StateEnginePicker resolves the state-engine client per workflow_id.
	StateEnginePicker StateEnginePicker

	// IdGenerator generates unique IDs
	IdGenerator services_pb.IdGeneratorServiceClient

	// HTTPClient is the HTTP client for making lambda calls. Optional.
	// When nil, defaults to safehttp.NewClient — which blocks dialing
	// loopback, private, link-local, CGNAT and cloud-metadata addresses
	// (SSRF protection for user-controlled lambda URLs). Tests that use
	// httptest.NewServer must pass http.DefaultClient explicitly.
	HTTPClient *http.Client

	// SecretStore resolves secret references and persists secret inputs.
	SecretStore services_pb.SecretServiceClient
}

// EventProcessorService manages the event processor API service
type EventProcessorService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// gRPC service implementation
	eventProcessorServer *eventProcessorServer

	// Dependencies for event processing
	workflowStateStore services_pb.WorkflowStateServiceClient
	configurationStore services_pb.ConfigurationServiceClient
	eventStore         services_pb.EventServiceClient
	stateEnginePicker  StateEnginePicker
	idGenerator        services_pb.IdGeneratorServiceClient
	httpClient         *http.Client
	secretResolver     *secret.Resolver
	secretStore        services_pb.SecretServiceClient
	integrationsMgr    *integrations.Manager

	grpcAddr string
	log      *zap.SugaredLogger
}

// NewEventProcessorService creates and registers the event processor service
func NewEventProcessorService(ctx context.Context, params EventProcessorServiceParams) (*EventProcessorService, error) {
	// Create context with cancellation
	serviceCtx, cancel := context.WithCancel(ctx)

	// Default to an SSRF-hardened client so production paths are safe
	// without every caller having to remember. Tests override via params.
	httpClient := params.HTTPClient
	if httpClient == nil {
		httpClient = safehttp.NewClient(30 * time.Second)
	}

	// Create service struct
	service := &EventProcessorService{
		ctx:                serviceCtx,
		ctxCancel:          cancel,
		workflowStateStore: params.WorkflowStateStore,
		configurationStore: params.ConfigurationStore,
		eventStore:         params.EventStore,
		stateEnginePicker:  params.StateEnginePicker,
		idGenerator:        params.IdGenerator,
		httpClient:         httpClient,
		secretResolver:     secret.NewResolver(secret.ResolverOptions{}),
		secretStore:        params.SecretStore,
		log:                logger.S(),
	}

	// Wire the integration token-refresh manager when both a configuration store
	// (for re-fetch + persist) and a secret service (for resolving plaintext)
	// are available. Without these, the manager stays nil and MaybeRefresh is
	// a no-op — workflows will still run with whatever access_token the user
	// pasted, just no auto-refresh.
	if params.ConfigurationStore != nil && params.SecretStore != nil {
		service.integrationsMgr = integrations.NewManager(params.ConfigurationStore, params.SecretStore)
	}

	// Create gRPC server implementation
	service.eventProcessorServer = newEventProcessorServer(service)

	// Register gRPC services
	if params.Server != nil && params.Server.GRPCServer != nil {
		service.registerServices(params.Server.GRPCServer)
	}

	// Register HTTP routes if available (gRPC transcoding)
	if params.Server != nil && params.Server.HTTPRouter != nil && !params.SkipHTTPRegistration {
		service.grpcAddr = params.Server.Addr()
		service.registerHTTPRoutes(params.Server.HTTPRouter)
	}

	service.log.Info("EventProcessor service initialized")

	return service, nil
}

// registerServices registers all gRPC services
func (s *EventProcessorService) registerServices(grpcServer *grpc.Server) {
	services_pb.RegisterEventProcessorServer(grpcServer, s.eventProcessorServer)
	s.log.Info("Registered EventProcessor gRPC server")
}

// GetEventProcessorServer returns the gRPC server implementation.
func (s *EventProcessorService) GetEventProcessorServer() services_pb.EventProcessorServer {
	return s.eventProcessorServer
}

// registerHTTPRoutes wires the HTTP router to the generated grpc-gateway handlers
func (s *EventProcessorService) registerHTTPRoutes(router *mux.Router) {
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
	_ = services_pb.RegisterEventProcessorHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	router.PathPrefix("/").Handler(gwMux)

	s.log.Info("Registered EventProcessor HTTP routes (gRPC transcoding)")
}

// Close closes the event processor service
func (s *EventProcessorService) Close() error {
	s.log.Info("Shutting down event processor service")
	s.ctxCancel()
	s.log.Info("EventProcessor service shut down successfully")
	return nil
}
