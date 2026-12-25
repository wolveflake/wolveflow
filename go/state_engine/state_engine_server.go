// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"context"
	"fmt"

	"go.uber.org/zap"
	"google.golang.org/grpc/metadata"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// extractTenantMD extracts tenant metadata from a gRPC context, preserving
// the caller's org role so admin-only downstream operations (e.g. inline
// sub-workflow registration) succeed on the async path.
func extractTenantMD(ctx context.Context) metadata.MD {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		orgID := firstMDValue(md, auth.HeaderOrgID)
		if orgID != "" {
			return metadata.Pairs(
				auth.HeaderOrgID, orgID,
				auth.HeaderUserID, firstMDValue(md, auth.HeaderUserID),
				auth.HeaderOrgRole, firstMDValue(md, auth.HeaderOrgRole),
			)
		}
	}
	return nil
}

func firstMDValue(md metadata.MD, key string) string {
	if vals := md.Get(key); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// stateEngineServer implements the StateEngineService gRPC server
type stateEngineServer struct {
	services_pb.UnimplementedStateEngineServiceServer
	service *StateEngineService
	log     *zap.SugaredLogger
}

// newStateEngineServer creates a new stateEngineServer instance
func newStateEngineServer(service *StateEngineService) *stateEngineServer {
	return &stateEngineServer{
		service: service,
		log:     logger.S(),
	}
}

// HandleEventStateUpdate handles an event state update for a workflow
func (s *stateEngineServer) HandleEventStateUpdate(ctx context.Context, req *services_pb.HandleEventStateUpdateRequest) (*services_pb.HandleEventStateUpdateResponse, error) {
	workflowId := req.EventState.GetWorkflowId()
	s.log.Infof("HandleEventStateUpdate: workflow=%s, event=%s", workflowId, req.EventState.GetEventId())

	// Get the workflow state
	workflowState, err := s.service.GetWorkflowState(workflowId, extractTenantMD(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get workflow state %s: %w", workflowId, err)
	}

	// Propagate trace context so downstream steps stay in the same trace.
	workflowState.SetSpanContext(ctx)

	// Handle the event state update
	err = workflowState.HandleEventStateUpdate(req.EventState)
	if err != nil {
		return nil, fmt.Errorf("failed to handle event state update: %w", err)
	}

	return &services_pb.HandleEventStateUpdateResponse{}, nil
}

// HandleSubWorkflowStateUpdate handles a sub-workflow state update for a parent workflow
func (s *stateEngineServer) HandleSubWorkflowStateUpdate(ctx context.Context, req *services_pb.HandleSubWorkflowStateUpdateRequest) (*services_pb.HandleSubWorkflowStateUpdateResponse, error) {
	parentWorkflowId := req.SubWorkflowState.GetParentWorkflowId()
	subWorkflowId := req.SubWorkflowState.GetWorkflowId()
	s.log.Infof("HandleSubWorkflowStateUpdate: parent=%s, sub=%s", parentWorkflowId, subWorkflowId)

	// Get the parent workflow state
	parentWorkflowState, err := s.service.GetWorkflowState(parentWorkflowId, extractTenantMD(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get parent workflow state %s: %w", parentWorkflowId, err)
	}

	// Handle the sub-workflow state update
	err = parentWorkflowState.HandleSubWorkflowStateUpdate(req.SubWorkflowState)
	if err != nil {
		return nil, fmt.Errorf("failed to handle sub-workflow state update: %w", err)
	}

	return &services_pb.HandleSubWorkflowStateUpdateResponse{}, nil
}

// PauseWorkflow pauses an in-progress workflow
func (s *stateEngineServer) PauseWorkflow(ctx context.Context, req *services_pb.PauseWorkflowRequest) (*services_pb.PauseWorkflowResponse, error) {
	workflowId := req.GetWorkflowId()
	reason := req.GetReason()
	cancelProcessing := req.GetCancelProcessing()
	s.log.Infof("PauseWorkflow: workflow=%s, reason=%s, cancel_processing=%v", workflowId, reason, cancelProcessing)

	// Get the workflow state
	workflowState, err := s.service.GetWorkflowState(workflowId, extractTenantMD(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get workflow state %s: %w", workflowId, err)
	}

	// Pause the workflow
	if err := workflowState.Pause(reason); err != nil {
		return nil, fmt.Errorf("failed to pause workflow %s: %w", workflowId, err)
	}

	// If cancel_processing is requested, cancel any events currently being processed.
	// Treat cancellation as a workflow failure for metrics — a cancelled workflow
	// is a failed run from the user's perspective.
	if cancelProcessing {
		metrics.RecordWorkflowFailed()
		if err := s.cancelActiveEvents(ctx, workflowState); err != nil {
			s.log.Warnf("PauseWorkflow: failed to cancel some active events for workflow %s: %v", workflowId, err)
		}
	}

	return &services_pb.PauseWorkflowResponse{
		WorkflowState: workflowState.Proto(),
	}, nil
}

// cancelActiveEvents cancels any events that are currently being processed for the workflow.
// It iterates through all steps and calls EventProcessor.CancelProcessing for steps with
// EVENT_IN_PROGRESS status.
func (s *stateEngineServer) cancelActiveEvents(ctx context.Context, workflowState *WorkflowState) error {
	if s.service.eventProcessor == nil {
		s.log.Warn("cancelActiveEvents: eventProcessor is nil, skipping cancellation")
		return nil
	}

	proto := workflowState.Proto()
	workflowId := proto.GetWorkflowId()
	var lastErr error

	for stepId, stepState := range proto.Steps {
		if stepState.Status == model_pb.StepState_EVENT_IN_PROGRESS {
			eventId := stepState.GetEventId()
			if eventId == "" {
				s.log.Warnf("cancelActiveEvents: workflow %s step %d has EVENT_IN_PROGRESS but no event_id", workflowId, stepId)
				continue
			}

			s.log.Infof("cancelActiveEvents: cancelling event %s for workflow %s step %d", eventId, workflowId, stepId)

			_, err := s.service.eventProcessor.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
				EventId: eventId,
			})
			if err != nil {
				s.log.Warnf("cancelActiveEvents: failed to cancel event %s: %v", eventId, err)
				lastErr = err
				// Continue cancelling other events
			}
		}
	}

	return lastErr
}

// ResumeWorkflow resumes a paused workflow
func (s *stateEngineServer) ResumeWorkflow(ctx context.Context, req *services_pb.ResumeWorkflowRequest) (*services_pb.ResumeWorkflowResponse, error) {
	workflowId := req.GetWorkflowId()
	s.log.Infof("ResumeWorkflow: workflow=%s", workflowId)

	// Get the workflow state
	workflowState, err := s.service.GetWorkflowState(workflowId, extractTenantMD(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get workflow state %s: %w", workflowId, err)
	}

	// Resume the workflow
	if err := workflowState.Resume(); err != nil {
		return nil, fmt.Errorf("failed to resume workflow %s: %w", workflowId, err)
	}

	return &services_pb.ResumeWorkflowResponse{
		WorkflowState: workflowState.Proto(),
	}, nil
}
