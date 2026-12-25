// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"context"
	"sync"

	"github.com/gorilla/mux"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/server"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// StateEnginePicker resolves a StateEngineServiceClient for a given
// workflow_id. Under sharding this returns the client dialed at the shard
// that owns the workflow; under a single-shard deployment it returns the
// same client for every key. A nil picker disables parent-notify routing
// through the state engine and falls back to in-process parent load.
type StateEnginePicker func(workflowID string) services_pb.StateEngineServiceClient

// StateEngineServiceParams contains the parameters for creating a StateEngineService
type StateEngineServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register services on
	Server *server.Server

	// Model dependencies for workflow state management (gRPC client interfaces)
	WorkflowStateStore services_pb.WorkflowStateServiceClient
	EventStore         services_pb.EventServiceClient
	EventProcessor     services_pb.EventProcessorClient
	IdGeneratorStore   services_pb.IdGeneratorServiceClient
	ConfigurationStore services_pb.ConfigurationServiceClient

	// StateEnginePicker resolves the state-engine client for sub-workflow
	// parent notifications. Optional — nil disables the optimized routing
	// and falls back to the direct-load path (used in unit tests).
	StateEnginePicker StateEnginePicker

	// SkipHTTPRegistration skips HTTP route registration (useful when another service handles it)
	SkipHTTPRegistration bool
}

// StateEngineService manages the state engine service
type StateEngineService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// gRPC service implementation
	stateEngineServer *stateEngineServer

	// Store dependencies (gRPC client interfaces)
	workflowStateStore services_pb.WorkflowStateServiceClient
	eventStore         services_pb.EventServiceClient
	eventProcessor     services_pb.EventProcessorClient
	idGeneratorStore   services_pb.IdGeneratorServiceClient
	configurationStore services_pb.ConfigurationServiceClient
	stateEnginePicker  StateEnginePicker

	// Cache of active workflow states
	workflowStates sync.Map

	grpcAddr string
	log      *zap.SugaredLogger
}

// NewStateEngineService creates and registers the state engine service
func NewStateEngineService(ctx context.Context, params StateEngineServiceParams) (*StateEngineService, error) {
	// Create context with cancellation
	serviceCtx, cancel := context.WithCancel(ctx)

	// Create service struct
	service := &StateEngineService{
		ctx:                serviceCtx,
		ctxCancel:          cancel,
		workflowStateStore: params.WorkflowStateStore,
		eventStore:         params.EventStore,
		eventProcessor:     params.EventProcessor,
		idGeneratorStore:   params.IdGeneratorStore,
		configurationStore: params.ConfigurationStore,
		stateEnginePicker:  params.StateEnginePicker,
		log:                logger.S(),
	}

	// Create gRPC server implementation
	service.stateEngineServer = newStateEngineServer(service)

	// Register gRPC services
	if params.Server != nil && params.Server.GRPCServer != nil {
		service.registerServices(params.Server.GRPCServer)
	}

	// Register HTTP routes if available (gRPC transcoding)
	if params.Server != nil && params.Server.HTTPRouter != nil && !params.SkipHTTPRegistration {
		service.grpcAddr = params.Server.Addr()
		service.registerHTTPRoutes(params.Server.HTTPRouter)
	}

	service.log.Info("State engine service initialized")

	return service, nil
}

// registerServices registers all gRPC services
func (s *StateEngineService) registerServices(grpcServer *grpc.Server) {
	services_pb.RegisterStateEngineServiceServer(grpcServer, s.stateEngineServer)
	s.log.Info("Registered StateEngineService gRPC server")
}

// GetStateEngineServer returns the gRPC server implementation.
func (s *StateEngineService) GetStateEngineServer() services_pb.StateEngineServiceServer {
	return s.stateEngineServer
}

// SetEventProcessor updates the event processor used by workflow state creation.
func (s *StateEngineService) SetEventProcessor(processor services_pb.EventProcessorClient) {
	s.eventProcessor = processor
}

// registerHTTPRoutes wires the HTTP router to the generated grpc-gateway handlers
func (s *StateEngineService) registerHTTPRoutes(router *mux.Router) {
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
	_ = services_pb.RegisterStateEngineServiceHandlerFromEndpoint(ctx, gwMux, s.grpcAddr, dialOpts)

	router.PathPrefix("/").Handler(gwMux)

	s.log.Info("Registered StateEngineService HTTP routes (gRPC transcoding)")
}

// GetWorkflowState returns a cached or loaded workflow state.
// The tenantMD parameter carries tenant metadata for gRPC calls made during loading.
func (s *StateEngineService) GetWorkflowState(workflowId string, tenantMD ...metadata.MD) (*WorkflowState, error) {
	// Check cache first
	if cached, ok := s.workflowStates.Load(workflowId); ok {
		return cached.(*WorkflowState), nil
	}

	// Load from storage
	params := WorkflowStateParams{
		WorkflowStateStore: s.workflowStateStore,
		EventStore:         s.eventStore,
		EventProcessor:     s.eventProcessor,
		IdGeneratorStore:   s.idGeneratorStore,
		ConfigurationStore: s.configurationStore,
		StateEnginePicker:  s.stateEnginePicker,
		CacheWorkflow: func(workflowId string, ws *WorkflowState) {
			s.workflowStates.Store(workflowId, ws)
		},
	}
	if len(tenantMD) > 0 && tenantMD[0] != nil {
		params.TenantMD = tenantMD[0]
	}

	workflowState, err := LoadWorkflowState(workflowId, params)
	if err != nil {
		return nil, err
	}

	// Concurrent cache misses (e.g. parallel steps of a brand-new run
	// completing together) must converge on ONE instance: the instance mutex
	// is the only serialization for the read-modify-write persist, so two
	// live instances for the same workflow silently lose step updates.
	if actual, loaded := s.workflowStates.LoadOrStore(workflowId, workflowState); loaded {
		return actual.(*WorkflowState), nil
	}

	return workflowState, nil
}

// Close closes the state engine service
func (s *StateEngineService) Close() error {
	s.log.Info("Shutting down state engine service")
	s.ctxCancel()
	s.log.Info("State engine service shut down successfully")
	return nil
}
