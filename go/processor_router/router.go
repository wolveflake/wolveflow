// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package processor_router

import (
	"context"
	"fmt"

	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// clientAsServer adapts an EventProcessorClient to the EventProcessorServer interface,
// allowing gRPC clients to be used where server interfaces are expected (e.g. routing
// to an external service).
type clientAsServer struct {
	services_pb.UnimplementedEventProcessorServer
	client services_pb.EventProcessorClient
}

// ClientAsServer wraps an EventProcessorClient as an EventProcessorServer.
func ClientAsServer(client services_pb.EventProcessorClient) services_pb.EventProcessorServer {
	return &clientAsServer{client: client}
}

func (c *clientAsServer) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	return c.client.ProcessEvent(ctx, req)
}

func (c *clientAsServer) ExecuteEvent(ctx context.Context, req *services_pb.ExecuteEventRequest) (*services_pb.ExecuteEventResponse, error) {
	return c.client.ExecuteEvent(ctx, req)
}

func (c *clientAsServer) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	return c.client.CancelProcessing(ctx, req)
}

// ProcessorRouterParams contains the parameters for creating a ProcessorRouter
type ProcessorRouterParams struct {
	// HTTPProcessor handles HTTP processor events (lambda calls)
	HTTPProcessor services_pb.EventProcessorServer

	// DelayedProcessor handles delayed processor events
	DelayedProcessor services_pb.EventProcessorServer

	// WorkflowStateStore provides access to workflow state
	WorkflowStateStore services_pb.WorkflowStateServiceClient

	// ConfigurationStore provides access to workflow configurations
	ConfigurationStore services_pb.ConfigurationServiceClient
}

// ProcessorRouter routes event processing requests to the appropriate processor
// based on the step's processor type configuration.
type ProcessorRouter struct {
	services_pb.UnimplementedEventProcessorServer

	httpProcessor    services_pb.EventProcessorServer
	delayedProcessor services_pb.EventProcessorServer

	workflowStateStore services_pb.WorkflowStateServiceClient
	configurationStore services_pb.ConfigurationServiceClient

	log *zap.SugaredLogger
}

// NewProcessorRouter creates a new ProcessorRouter
func NewProcessorRouter(params ProcessorRouterParams) (*ProcessorRouter, error) {
	if params.WorkflowStateStore == nil {
		return nil, fmt.Errorf("WorkflowStateStore is required")
	}
	if params.ConfigurationStore == nil {
		return nil, fmt.Errorf("ConfigurationStore is required")
	}

	return &ProcessorRouter{
		httpProcessor:      params.HTTPProcessor,
		delayedProcessor:   params.DelayedProcessor,
		workflowStateStore: params.WorkflowStateStore,
		configurationStore: params.ConfigurationStore,
		log:                logger.S(),
	}, nil
}

// ProcessEvent routes the event to the appropriate processor based on the step's processor type.
func (r *ProcessorRouter) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	eventState := req.GetEventState()
	if eventState == nil {
		return nil, status.Errorf(codes.InvalidArgument, "event_state is required")
	}

	r.log.Infof("ProcessorRouter: routing event %s for workflow %s, step %d",
		req.GetEvent().GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId())

	// Get the processor type for this step
	processorType, err := r.getProcessorType(ctx, eventState)
	if err != nil {
		r.log.Errorf("ProcessorRouter: failed to get processor type: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to get processor type: %v", err)
	}

	// Route to the appropriate processor
	switch processorType {
	case configs.ProcessorTypeHTTP, configs.ProcessorTypeIntegration:
		if r.httpProcessor == nil {
			return nil, status.Errorf(codes.Unimplemented, "HTTP processor not configured")
		}
		// IntegrationProcessor is dispatched through the HTTP processor — the
		// configs layer synthesizes a Lambda with the registry's LambdaTarget URL,
		// so from here on it looks identical to an HTTP processor with one lambda.
		r.log.Infof("ProcessorRouter: routing to HTTP processor (type=%v)", processorType)
		return r.httpProcessor.ProcessEvent(ctx, req)

	case configs.ProcessorTypeDelayed:
		if r.delayedProcessor == nil {
			return nil, status.Errorf(codes.Unimplemented, "Delayed processor not configured")
		}
		r.log.Infof("ProcessorRouter: routing to Delayed processor")
		return r.delayedProcessor.ProcessEvent(ctx, req)

	case configs.ProcessorTypeApproval:
		return nil, status.Errorf(codes.Unimplemented, "Approval processor not yet implemented")

	default:
		return nil, status.Errorf(codes.Unimplemented, "unsupported processor type: %v", processorType)
	}
}

// ExecuteEvent routes an already-hydrated WAL event to the appropriate
// processor. The durable dispatch path calls this after
// pulling an event_id off the WAL and hydrating it from durable storage — the
// event has already cleared the durability boundary, so we skip durability
// routing and hand the event straight to the processor that owns the step.
func (r *ProcessorRouter) ExecuteEvent(ctx context.Context, req *services_pb.ExecuteEventRequest) (*services_pb.ExecuteEventResponse, error) {
	eventState := req.GetEventState()
	if eventState == nil {
		return nil, status.Errorf(codes.InvalidArgument, "event_state is required")
	}

	r.log.Infof("ProcessorRouter: executing event %s for workflow %s, step %d",
		req.GetEvent().GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId())

	processorType, err := r.getProcessorType(ctx, eventState)
	if err != nil {
		r.log.Errorf("ProcessorRouter: failed to get processor type: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to get processor type: %v", err)
	}

	switch processorType {
	case configs.ProcessorTypeHTTP, configs.ProcessorTypeIntegration:
		if r.httpProcessor == nil {
			return nil, status.Errorf(codes.Unimplemented, "HTTP processor not configured")
		}
		r.log.Infof("ProcessorRouter: routing ExecuteEvent to HTTP processor (type=%v)", processorType)
		return r.httpProcessor.ExecuteEvent(ctx, req)

	case configs.ProcessorTypeDelayed:
		if r.delayedProcessor == nil {
			return nil, status.Errorf(codes.Unimplemented, "Delayed processor not configured")
		}
		r.log.Infof("ProcessorRouter: routing ExecuteEvent to Delayed processor")
		return r.delayedProcessor.ExecuteEvent(ctx, req)

	case configs.ProcessorTypeApproval:
		return nil, status.Errorf(codes.Unimplemented, "Approval processor not yet implemented")

	default:
		return nil, status.Errorf(codes.Unimplemented, "unsupported processor type: %v", processorType)
	}
}

// CancelProcessing routes the cancellation to the appropriate processor.
// Note: This currently cancels on all configured processors since we don't know
// which processor is handling the event without looking it up.
func (r *ProcessorRouter) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "event_id is required")
	}

	r.log.Infof("ProcessorRouter: attempting to cancel event %s", eventId)

	// Try to cancel on HTTP processor first
	if r.httpProcessor != nil {
		resp, err := r.httpProcessor.CancelProcessing(ctx, req)
		if err == nil {
			r.log.Infof("ProcessorRouter: cancelled event %s via HTTP processor", eventId)
			return resp, nil
		}
		if status.Code(err) != codes.NotFound {
			return nil, err
		}
	}

	// Try delayed processor
	if r.delayedProcessor != nil {
		resp, err := r.delayedProcessor.CancelProcessing(ctx, req)
		if err == nil {
			r.log.Infof("ProcessorRouter: cancelled event %s via Delayed processor", eventId)
			return resp, nil
		}
		if status.Code(err) != codes.NotFound {
			return nil, err
		}
	}

	return nil, status.Errorf(codes.NotFound, "event %s not found in any processor", eventId)
}

// getProcessorType retrieves the processor type for the given step
func (r *ProcessorRouter) getProcessorType(ctx context.Context, eventState *model_pb.EventState) (configs.ProcessorType, error) {
	// Get workflow state to find the workflow_cfg_id
	workflowStateResp, err := r.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: eventState.GetWorkflowId(),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get workflow state: %w", err)
	}

	workflowState := workflowStateResp.GetWorkflowState()
	if workflowState == nil {
		return 0, fmt.Errorf("workflow state not found for workflow_id: %s", eventState.GetWorkflowId())
	}

	workflowCfgId := workflowState.GetWorkflowCfgId()
	if workflowCfgId == "" {
		return 0, fmt.Errorf("workflow_cfg_id not set in workflow state")
	}

	// Get workflow configuration
	cfgResp, err := r.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: workflowCfgId,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to get workflow configuration: %w", err)
	}

	workflowCfgProto := cfgResp.GetWorkflowCfg()
	if workflowCfgProto == nil {
		return 0, fmt.Errorf("workflow configuration not found for workflow_cfg_id: %s", workflowCfgId)
	}

	// Resolve processor_id references to inline processor definitions
	// Convert proto to typed Workflow config, resolving processor_id references
	// against the store. The proto is not modified — referenced processors stay
	// references in the stored configuration.
	workflowCfg, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, r.configurationStore)
	if err != nil {
		return 0, fmt.Errorf("failed to create workflow config: %w", err)
	}

	// Get the step configuration
	step, err := workflowCfg.StepById(eventState.GetStepId())
	if err != nil {
		return 0, fmt.Errorf("step %d not found: %w", eventState.GetStepId(), err)
	}

	// Get processor type
	processor := step.Processor
	if processor == nil {
		return 0, fmt.Errorf("no processor configured for step %d", eventState.GetStepId())
	}

	return processor.Type(), nil
}
