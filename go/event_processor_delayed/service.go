// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_delayed

import (
	"context"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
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

// DelayedEventProcessorServiceParams contains the parameters for creating a DelayedEventProcessorService
type DelayedEventProcessorServiceParams struct {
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
}

// DelayedEventProcessorService manages the delayed event processor service
type DelayedEventProcessorService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	// gRPC service implementation
	delayedProcessorServer *delayedProcessorServer

	// Dependencies for event processing
	workflowStateStore services_pb.WorkflowStateServiceClient
	configurationStore services_pb.ConfigurationServiceClient
	eventStore         services_pb.EventServiceClient
	stateEnginePicker  StateEnginePicker
	idGenerator        services_pb.IdGeneratorServiceClient

	log *zap.SugaredLogger
}

// NewDelayedEventProcessorService creates a new delayed event processor service
func NewDelayedEventProcessorService(ctx context.Context, params DelayedEventProcessorServiceParams) (*DelayedEventProcessorService, error) {
	// Create context with cancellation
	serviceCtx, cancel := context.WithCancel(ctx)

	// Create service struct
	service := &DelayedEventProcessorService{
		ctx:                serviceCtx,
		ctxCancel:          cancel,
		workflowStateStore: params.WorkflowStateStore,
		configurationStore: params.ConfigurationStore,
		eventStore:         params.EventStore,
		stateEnginePicker:  params.StateEnginePicker,
		idGenerator:        params.IdGenerator,
		log:                logger.S(),
	}

	// Create gRPC server implementation
	service.delayedProcessorServer = newDelayedProcessorServer(service)

	// Start background processing loop
	go service.delayedProcessorServer.processLoop()

	service.log.Info("DelayedEventProcessor service initialized")

	return service, nil
}

// GetDelayedProcessorServer returns the gRPC server implementation.
func (s *DelayedEventProcessorService) GetDelayedProcessorServer() services_pb.EventProcessorServer {
	return s.delayedProcessorServer
}

// Close closes the delayed event processor service
func (s *DelayedEventProcessorService) Close() error {
	s.log.Info("Shutting down delayed event processor service")
	s.ctxCancel()
	s.log.Info("DelayedEventProcessor service shut down successfully")
	return nil
}
