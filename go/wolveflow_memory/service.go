// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/secret"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/event_processor_delayed"
	"github.com/wolveflake/wolveflow/go/event_processor_memory"
	"github.com/wolveflake/wolveflow/go/model_memory"
	"github.com/wolveflake/wolveflow/go/processor_router"
	"github.com/wolveflake/wolveflow/go/ratelimit"
	"github.com/wolveflake/wolveflow/go/secret_manager"
	"github.com/wolveflake/wolveflow/go/state_engine"
	"github.com/wolveflake/wolveflow/go/triggers"
	"github.com/wolveflake/wolveflow/go/triggers/cron"
	"github.com/wolveflake/wolveflow/go/workflow_api"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// WolveflowMemoryServiceParams contains the parameters for creating a WolveflowMemoryService
// Extension starts an optional service on the runtime's server: it registers
// its gRPC services on srv.GRPCServer and any HTTP routes on srv.HTTPRouter,
// and returns what to close at shutdown.
type Extension func(ctx context.Context, srv *server.Server) (io.Closer, error)

type WolveflowMemoryServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register services on
	Server *server.Server

	// AllowUnverifiedIdentityHeaders permits caller-supplied tenant identity on
	// the HTTP gateway. This is unsafe outside isolated local/test harnesses.
	AllowUnverifiedIdentityHeaders bool

	// Triggers contains trigger service configuration.
	// Server, SkipHTTPRegistration, FrontendClient, and IdGeneratorStore
	// are set internally and do not need to be provided.
	Triggers triggers.TriggerServiceParams

	// Extensions add services that are not part of the runtime itself, such
	// as a platform connector. Each runs once, on the shared server, before the
	// /v1 gateway is mounted, so routes it adds under /v1/<name> take
	// precedence. Extensions are closed after the triggers, in reverse order.
	Extensions []Extension

	// RateLimitConfigFile is the path to the rate limit configuration JSON file.
	RateLimitConfigFile string

	// RateLimitConfigJSON is an inline JSON string for rate limit configuration.
	RateLimitConfigJSON string

	// DurableWorkflowStateStore is an optional second workflow-state store.
	// When set, the workflow API reads state from the in-memory store first
	// and falls back to this one, and lists merge both. The caller owns its
	// connection. Nil means every run lives in memory only.
	DurableWorkflowStateStore services_pb.WorkflowStateServiceClient

	// RejectDurableWorkflows refuses to start workflows marked is_durable
	// instead of running them in memory. The standalone binary sets it; it
	// has no durable store.
	RejectDurableWorkflows bool

	// HTTPClient is forwarded to the embedded event-processor for lambda
	// calls. Optional — when nil, event_processor_memory falls back to
	// an SSRF-hardened safehttp client. Tests that point lambdas at
	// httptest servers (loopback) must set this to http.DefaultClient.
	HTTPClient *http.Client

	// SecretService stores and resolves secrets. Optional — when nil, the
	// Kubernetes-backed secret manager is used. The standalone binary passes
	// an in-memory store because it has no cluster to write secrets to.
	SecretService services_pb.SecretServiceServer
}

// WolveflowMemoryService combines ModelMemoryService, StateEngineService, and the workflow API
// with shared in-memory model implementations
type WolveflowMemoryService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// Shared store implementations (proto service interfaces)
	idGeneratorStore   services_pb.IdGeneratorServiceServer
	eventStore         services_pb.EventServiceServer
	eventProcessor     services_pb.EventProcessorServer
	workflowStateStore services_pb.WorkflowStateServiceServer
	configurationStore services_pb.ConfigurationServiceServer

	// Sub-services
	eventProcessorService        *event_processor_memory.EventProcessorService
	delayedEventProcessorService *event_processor_delayed.DelayedEventProcessorService
	processorRouter              *processor_router.ProcessorRouter
	modelMemoryService           *model_memory.ModelMemoryService
	stateEngineService           *state_engine.StateEngineService
	workflowAPIServer            *workflow_api.Server
	triggerService               *triggers.TriggerService
	extensions                   []io.Closer
	cronScheduler                *cron.CronTriggerScheduler
	secretService                services_pb.SecretServiceServer

	selfConn *grpc.ClientConn
	grpcAddr string
	log      *zap.SugaredLogger
}

// NewWolveflowMemoryService creates and registers all wolveflow memory services
func NewWolveflowMemoryService(ctx context.Context, params WolveflowMemoryServiceParams) (*WolveflowMemoryService, error) {
	// Create context with cancellation
	serviceCtx, cancel := context.WithCancel(ctx)

	// Create shared store implementations (proto service interfaces)
	idGeneratorStore := model_memory.NewIdGeneratorStore()
	eventStore := model_memory.NewEventStore()
	var eventProcessor services_pb.EventProcessorServer
	workflowStateStore := model_memory.NewWorkflowStateStore()
	configurationStore := model_memory.NewConfigurationStore()

	// Create service struct
	service := &WolveflowMemoryService{
		ctx:                serviceCtx,
		ctxCancel:          cancel,
		idGeneratorStore:   idGeneratorStore,
		eventStore:         eventStore,
		eventProcessor:     eventProcessor,
		workflowStateStore: workflowStateStore,
		configurationStore: configurationStore,
		log:                logger.S(),
	}

	// Create ModelMemoryService with shared stores (skip HTTP registration)
	// EventProcessorStore is nil - EventProcessorMemory will handle EventProcessor registration
	modelMemoryParams := model_memory.ModelMemoryServiceParams{
		Server:               params.Server,
		IdGeneratorStore:     idGeneratorStore,
		EventStore:           eventStore,
		EventProcessorStore:  nil, // Handled by event_processor_memory
		WorkflowStateStore:   workflowStateStore,
		ConfigurationStore:   configurationStore,
		SkipHTTPRegistration: true,
	}
	modelMemoryService, err := model_memory.NewModelMemoryService(serviceCtx, modelMemoryParams)
	if err != nil {
		cancel()
		return nil, err
	}
	service.modelMemoryService = modelMemoryService

	// Create gRPC client connection to own server for StateEngine and FrontendService.
	// grpc.NewClient uses lazy connection so this works before Serve().
	selfConn, err := grpc.NewClient(params.Server.Addr(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(auth.ForwardTenantInterceptor()),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create self-connection: %w", err)
	}

	// Register SecretService to centralize secret persistence/resolution.
	secretService := params.SecretService
	if secretService == nil {
		secretService = secret_manager.NewSecretManagerService(secret.ResolverOptions{})
	}
	if params.Server != nil && params.Server.GRPCServer != nil {
		services_pb.RegisterSecretServiceServer(params.Server.GRPCServer, secretService)
	}
	service.secretService = secretService
	secretClient := services_pb.NewSecretServiceClient(selfConn)

	// Create StateEngineService with gRPC clients to own server (skip HTTP registration).
	// In-process harness is a single logical shard: the picker returns the
	// same self-connected client for every workflow_id.
	selfStateEngineClient := services_pb.NewStateEngineServiceClient(selfConn)
	stateEngineParams := state_engine.StateEngineServiceParams{
		Server:             params.Server,
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(selfConn),
		EventStore:         services_pb.NewEventServiceClient(selfConn),
		EventProcessor:     nil, // Set after ProcessorRouter is registered on gRPC
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(selfConn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(selfConn),
		StateEnginePicker: func(string) services_pb.StateEngineServiceClient {
			return selfStateEngineClient
		},
		SkipHTTPRegistration: true,
	}
	stateEngineService, err := state_engine.NewStateEngineService(serviceCtx, stateEngineParams)
	if err != nil {
		cancel()
		return nil, err
	}
	service.stateEngineService = stateEngineService

	// Create EventProcessorService with gRPC clients to own server.
	// Server is nil to prevent registering on gRPC — ProcessorRouter will be registered instead
	// so that the workflow API's gRPC client routes through it for both HTTP and delayed processors.
	eventProcessorParams := event_processor_memory.EventProcessorServiceParams{
		Server:               nil,
		SkipHTTPRegistration: true,
		WorkflowStateStore:   services_pb.NewWorkflowStateServiceClient(selfConn),
		ConfigurationStore:   services_pb.NewConfigurationServiceClient(selfConn),
		EventStore:           services_pb.NewEventServiceClient(selfConn),
		StateEnginePicker:    event_processor_memory.StateEnginePickerFromClient(selfStateEngineClient),
		IdGenerator:          services_pb.NewIdGeneratorServiceClient(selfConn),
		HTTPClient:           params.HTTPClient,
		SecretStore:          secretClient,
	}
	eventProcessorService, err := event_processor_memory.NewEventProcessorService(serviceCtx, eventProcessorParams)
	if err != nil {
		cancel()
		return nil, err
	}
	service.eventProcessorService = eventProcessorService
	service.eventProcessor = eventProcessorService.GetEventProcessorServer()

	// Create DelayedEventProcessorService with gRPC clients to own server
	delayedEventProcessorParams := event_processor_delayed.DelayedEventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(selfConn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(selfConn),
		EventStore:         services_pb.NewEventServiceClient(selfConn),
		StateEnginePicker:  event_processor_delayed.StateEnginePickerFromClient(selfStateEngineClient),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(selfConn),
	}
	delayedEventProcessorService, err := event_processor_delayed.NewDelayedEventProcessorService(serviceCtx, delayedEventProcessorParams)
	if err != nil {
		cancel()
		return nil, err
	}
	service.delayedEventProcessorService = delayedEventProcessorService

	// Create ProcessorRouter to route events to the appropriate processor
	processorRouterParams := processor_router.ProcessorRouterParams{
		HTTPProcessor:      service.eventProcessor,
		DelayedProcessor:   delayedEventProcessorService.GetDelayedProcessorServer(),
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(selfConn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(selfConn),
	}
	processorRouter, err := processor_router.NewProcessorRouter(processorRouterParams)
	if err != nil {
		cancel()
		return nil, err
	}
	service.processorRouter = processorRouter

	// Register ProcessorRouter as the EventProcessor on gRPC so that the workflow API's
	// gRPC client routes events through it (handling both HTTP and delayed processors).
	if params.Server != nil && params.Server.GRPCServer != nil {
		services_pb.RegisterEventProcessorServer(params.Server.GRPCServer, processorRouter)
	}

	// Set the ProcessorRouter as the event processor for the StateEngine.
	// Uses gRPC client via selfConn so events route through the ProcessorRouter on gRPC.
	stateEngineService.SetEventProcessor(services_pb.NewEventProcessorClient(selfConn))

	// Create RateLimitService and register on gRPC
	rlService, err := ratelimit.NewRateLimitService(ratelimit.RateLimitServiceParams{
		ConfigFile: params.RateLimitConfigFile,
		ConfigJSON: params.RateLimitConfigJSON,
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create rate limit service: %w", err)
	}
	if params.Server != nil && params.Server.GRPCServer != nil {
		services_pb.RegisterRateLimitServiceServer(params.Server.GRPCServer, rlService)
	}

	// Create rate limit client via self-connection
	rateLimitClient := services_pb.NewRateLimitServiceClient(selfConn)

	// Wire rate limit client to configuration store
	configurationStore.SetRateLimitClient(rateLimitClient)
	configurationStore.SetSecretClient(secretClient)

	// Build routing workflow state client for reads that span memory + durable stores
	memoryWsClient := services_pb.NewWorkflowStateServiceClient(selfConn)
	routingWsClient := workflow_api.NewRoutingWorkflowStateClient(memoryWsClient, params.DurableWorkflowStateStore)

	// Register the workflow API (FrontendService gRPC). Triggers and the HTTP
	// gateway reach it through the self-connection.
	workflowAPIServer := workflow_api.NewServer(workflow_api.Params{
		WorkflowStateStore: routingWsClient,
		EventStore:         services_pb.NewEventServiceClient(selfConn),
		EventProcessor:     services_pb.NewEventProcessorClient(selfConn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(selfConn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(selfConn),
		StateEnginePicker:  workflow_api.StateEnginePickerFromClient(selfStateEngineClient),
		RateLimitClient:    rateLimitClient,
		RejectDurable:      params.RejectDurableWorkflows,
	})
	if params.Server != nil && params.Server.GRPCServer != nil {
		services_pb.RegisterFrontendServiceServer(params.Server.GRPCServer, workflowAPIServer)
	}
	service.workflowAPIServer = workflowAPIServer
	service.selfConn = selfConn

	// Create TriggerService — override internal fields
	service.cronScheduler = params.Triggers.CronScheduler
	params.Triggers.Server = params.Server
	params.Triggers.SkipHTTPRegistration = true // We handle HTTP registration in registerHTTPRoutes
	params.Triggers.FrontendClient = services_pb.NewFrontendServiceClient(selfConn)
	params.Triggers.IdGeneratorStore = services_pb.NewIdGeneratorServiceClient(selfConn)
	params.Triggers.SecretStore = secretClient
	triggerService, err := triggers.NewTriggerService(serviceCtx, params.Triggers)
	if err != nil {
		cancel()
		return nil, err
	}
	service.triggerService = triggerService

	for _, ext := range params.Extensions {
		closer, err := ext(serviceCtx, params.Server)
		if err != nil {
			for i := len(service.extensions) - 1; i >= 0; i-- {
				_ = service.extensions[i].Close()
			}
			cancel()
			return nil, fmt.Errorf("start extension: %w", err)
		}
		service.extensions = append(service.extensions, closer)
	}

	// Register unified HTTP routes
	if params.Server != nil && params.Server.HTTPRouter != nil {
		service.grpcAddr = params.Server.Addr()
		service.registerHTTPRoutes(params.Server.HTTPRouter, params.AllowUnverifiedIdentityHeaders)
	}

	service.log.Info("Wolveflow memory service initialized")

	return service, nil
}

// registerHTTPRoutes registers all HTTP routes for all services on a single gateway mux
func (s *WolveflowMemoryService) registerHTTPRoutes(router *mux.Router, allowUnverifiedIdentityHeaders bool) {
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
	headerMatcher := auth.WolveflowHeaderMatcher
	if allowUnverifiedIdentityHeaders {
		headerMatcher = auth.UnverifiedIdentityHeaderMatcher
	}
	gwMux := runtime.NewServeMux(
		runtime.WithMarshalerOption(runtime.MIMEWildcard, marshaler),
		runtime.WithIncomingHeaderMatcher(headerMatcher),
	)

	dialOpts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}

	// Register ModelMemoryService HTTP handlers
	_ = services_pb.RegisterIdGeneratorServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterEventServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterEventProcessorHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterWorkflowStateServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)
	_ = services_pb.RegisterConfigurationServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register StateEngineService HTTP handlers
	_ = services_pb.RegisterStateEngineServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register FrontendService HTTP handlers
	_ = services_pb.RegisterFrontendServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register RateLimitService HTTP handlers
	_ = services_pb.RegisterRateLimitServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register SecretService HTTP handlers.
	_ = services_pb.RegisterSecretServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	// Register TriggerService HTTP handlers (if triggers are enabled)
	if s.triggerService != nil {
		_ = triggers_pb.RegisterTriggerServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

		// Register webhook handler for /v1/hooks/{org_id}/{custom_path}.
		// Resolves the trigger ID from the URL path and delegates to WebhookHandler.
		wh := s.triggerService.NewWebhookHandler()
		store := s.triggerService.GetTriggerStore()
		if resolver, ok := store.(triggers.TriggerPathResolver); ok {
			router.PathPrefix("/v1/hooks/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				triggerID := resolver.ResolveTriggerByPath(r.URL.Path)
				if triggerID == "" {
					http.NotFound(w, r)
					return
				}
				// Extract org_id from path: /v1/hooks/{org_id}/...
				parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/v1/hooks/"), "/", 2)
				if len(parts) >= 1 {
					orgID := parts[0]
					ctx := metadata.NewIncomingContext(r.Context(), metadata.Pairs(
						auth.HeaderOrgID, orgID,
					))
					r = r.WithContext(ctx)
				}
				wh.HandleWebhook(w, r, triggerID)
			}).Methods("POST")
		}
	}

	// Only handle /v1 paths for gRPC transcoding, leaving other paths for static file serving
	router.PathPrefix("/v1").Handler(gwMux)

	s.log.Info("Registered all HTTP routes (gRPC transcoding)")
}

// Close closes the wolveflow memory service and all sub-services
func (s *WolveflowMemoryService) Close() error {
	s.log.Info("Shutting down wolveflow memory service")

	// Close triggers first (depends on the workflow API)
	if s.triggerService != nil {
		_ = s.triggerService.Close()
	}
	if s.cronScheduler != nil {
		s.cronScheduler.Stop()
	}

	for i := len(s.extensions) - 1; i >= 0; i-- {
		_ = s.extensions[i].Close()
	}
	if s.stateEngineService != nil {
		_ = s.stateEngineService.Close()
	}
	if s.eventProcessorService != nil {
		_ = s.eventProcessorService.Close()
	}
	if s.delayedEventProcessorService != nil {
		_ = s.delayedEventProcessorService.Close()
	}
	if s.modelMemoryService != nil {
		_ = s.modelMemoryService.Close()
	}
	if s.selfConn != nil {
		_ = s.selfConn.Close()
	}

	s.ctxCancel()
	s.log.Info("Wolveflow memory service shut down successfully")
	return nil
}

// GetIdGeneratorStore returns the shared IdGenerator store implementation
func (s *WolveflowMemoryService) GetIdGeneratorStore() services_pb.IdGeneratorServiceServer {
	return s.idGeneratorStore
}

// GetEventStore returns the shared Event store implementation
func (s *WolveflowMemoryService) GetEventStore() services_pb.EventServiceServer {
	return s.eventStore
}

// GetEventProcessor returns the shared EventProcessor implementation
func (s *WolveflowMemoryService) GetEventProcessor() services_pb.EventProcessorServer {
	return s.eventProcessor
}

// GetWorkflowStateStore returns the shared WorkflowState store implementation
func (s *WolveflowMemoryService) GetWorkflowStateStore() services_pb.WorkflowStateServiceServer {
	return s.workflowStateStore
}

// GetConfigurationStore returns the shared Configuration store implementation
func (s *WolveflowMemoryService) GetConfigurationStore() services_pb.ConfigurationServiceServer {
	return s.configurationStore
}

// GetFrontendServer returns the FrontendService gRPC server implementation
func (s *WolveflowMemoryService) GetFrontendServer() services_pb.FrontendServiceServer {
	if s.workflowAPIServer == nil {
		return nil
	}
	return s.workflowAPIServer
}

// RegisterWorkflowConfig registers a workflow configuration in the configuration store.
// This is a convenience method for registering static workflow configurations.
func (s *WolveflowMemoryService) RegisterWorkflowConfig(ctx context.Context, cfg *model_pb.Workflow) error {
	_, err := s.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: cfg,
	})
	return err
}
