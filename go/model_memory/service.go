// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"

	"go.uber.org/zap"
	"google.golang.org/grpc"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/server"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// ModelMemoryServiceParams contains the parameters for creating a ModelMemoryService
type ModelMemoryServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register services on
	Server *server.Server

	// GRPCServer is the gRPC server to register services on
	GRPCServer *grpc.Server

	// Optional pre-created store implementations (if nil, will be created internally)
	IdGeneratorStore    services_pb.IdGeneratorServiceServer
	EventStore          services_pb.EventServiceServer
	EventProcessorStore services_pb.EventProcessorServer
	WorkflowStateStore  services_pb.WorkflowStateServiceServer
	ConfigurationStore  services_pb.ConfigurationServiceServer

	// SkipHTTPRegistration skips HTTP route registration (useful when another service handles it)
	SkipHTTPRegistration bool

	// AllowUnverifiedIdentityHeaders permits caller-supplied tenant identity on
	// the HTTP gateway. This is unsafe outside isolated local/test harnesses.
	AllowUnverifiedIdentityHeaders bool
}

// ModelMemoryService manages the in-memory model implementations and their gRPC services
type ModelMemoryService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// Store implementations (implement proto service interfaces)
	idGeneratorStore    services_pb.IdGeneratorServiceServer
	eventStore          services_pb.EventServiceServer
	eventProcessorStore services_pb.EventProcessorServer
	workflowStateStore  services_pb.WorkflowStateServiceServer
	configurationStore  services_pb.ConfigurationServiceServer

	grpcAddr string
	log      *zap.SugaredLogger
}

// NewModelMemoryService creates and registers all model memory services
func NewModelMemoryService(ctx context.Context, params ModelMemoryServiceParams) (*ModelMemoryService, error) {
	// Create context with cancellation
	serviceCtx, cancel := context.WithCancel(ctx)

	// Use provided store implementations or create new ones
	idGeneratorStore := params.IdGeneratorStore
	if idGeneratorStore == nil {
		idGeneratorStore = NewIdGeneratorStore()
	}
	eventStore := params.EventStore
	if eventStore == nil {
		eventStore = NewEventStore()
	}
	// EventProcessorStore is optional - if nil, no EventProcessor will be registered
	// (use event_processor_memory or another service to handle EventProcessor)
	eventProcessorStore := params.EventProcessorStore
	workflowStateStore := params.WorkflowStateStore
	if workflowStateStore == nil {
		workflowStateStore = NewWorkflowStateStore()
	}
	configurationStore := params.ConfigurationStore
	if configurationStore == nil {
		configurationStore = NewConfigurationStore()
	}

	// Create service struct
	service := &ModelMemoryService{
		ctx:                 serviceCtx,
		ctxCancel:           cancel,
		idGeneratorStore:    idGeneratorStore,
		eventStore:          eventStore,
		eventProcessorStore: eventProcessorStore,
		workflowStateStore:  workflowStateStore,
		configurationStore:  configurationStore,
		log:                 logger.S(),
	}

	var grpcServer *grpc.Server
	if params.Server != nil {
		grpcServer = params.Server.GRPCServer
	}
	if grpcServer == nil {
		grpcServer = params.GRPCServer
	}

	// Register gRPC services
	if grpcServer != nil {
		service.registerServices(grpcServer)
	}

	// Register HTTP routes if available
	if params.Server != nil && params.Server.HTTPRouter != nil && !params.SkipHTTPRegistration {
		service.grpcAddr = params.Server.Addr()
		service.registerHTTPRoutes(params.Server.HTTPRouter, params.AllowUnverifiedIdentityHeaders)
	}

	service.log.Info("Model memory service initialized")

	return service, nil
}

// registerServices registers all gRPC services
func (s *ModelMemoryService) registerServices(grpcServer *grpc.Server) {
	services_pb.RegisterIdGeneratorServiceServer(grpcServer, s.idGeneratorStore)
	services_pb.RegisterEventServiceServer(grpcServer, s.eventStore)
	if s.eventProcessorStore != nil {
		services_pb.RegisterEventProcessorServer(grpcServer, s.eventProcessorStore)
	}
	services_pb.RegisterWorkflowStateServiceServer(grpcServer, s.workflowStateStore)
	services_pb.RegisterConfigurationServiceServer(grpcServer, s.configurationStore)
	s.log.Info("Registered model memory gRPC services")
}

// Close closes the model memory service
func (s *ModelMemoryService) Close() error {
	s.log.Info("Shutting down model memory service")
	s.ctxCancel()
	s.log.Info("Model memory service shut down successfully")
	return nil
}

// GetIdGeneratorStore returns the IdGenerator store implementation
func (s *ModelMemoryService) GetIdGeneratorStore() services_pb.IdGeneratorServiceServer {
	return s.idGeneratorStore
}

// GetEventStore returns the Event store implementation
func (s *ModelMemoryService) GetEventStore() services_pb.EventServiceServer {
	return s.eventStore
}

// GetEventProcessorStore returns the EventProcessor store implementation
func (s *ModelMemoryService) GetEventProcessorStore() services_pb.EventProcessorServer {
	return s.eventProcessorStore
}

// GetWorkflowStateStore returns the WorkflowState store implementation
func (s *ModelMemoryService) GetWorkflowStateStore() services_pb.WorkflowStateServiceServer {
	return s.workflowStateStore
}

// GetConfigurationStore returns the Configuration store implementation
func (s *ModelMemoryService) GetConfigurationStore() services_pb.ConfigurationServiceServer {
	return s.configurationStore
}
