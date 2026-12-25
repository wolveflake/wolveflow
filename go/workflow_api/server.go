// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package workflow_api

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// StateEnginePicker resolves a StateEngineServiceClient for a given
// workflow_id so control-plane calls (e.g. CancelWorkflow) land on the
// shard that owns the workflow.
type StateEnginePicker func(workflowID string) services_pb.StateEngineServiceClient

// StateEnginePickerFromClient returns a picker that ignores the key and
// always returns c — convenient for tests or single-shard deployments.
func StateEnginePickerFromClient(c services_pb.StateEngineServiceClient) StateEnginePicker {
	return func(string) services_pb.StateEngineServiceClient { return c }
}

// Params are the store and engine clients the workflow API runs against.
type Params struct {
	WorkflowStateStore services_pb.WorkflowStateServiceClient
	EventStore         services_pb.EventServiceClient
	EventProcessor     services_pb.EventProcessorClient
	IdGeneratorStore   services_pb.IdGeneratorServiceClient
	ConfigurationStore services_pb.ConfigurationServiceClient
	StateEnginePicker  StateEnginePicker

	// RateLimitClient enforces per-tenant resource limits. Optional: nil
	// disables rate limiting.
	RateLimitClient services_pb.RateLimitServiceClient

	// RejectDurable refuses to start workflows marked is_durable. Set it when
	// the runtime has no durable store, so a workflow that asks for durable
	// execution fails loudly instead of silently running in memory.
	RejectDurable bool
}

// Server implements the FrontendService gRPC API: triggering workflows and
// reading, streaming, cancelling, pausing, resuming and retrying runs. It has
// no HTTP gateway or identity-provider dependencies; the commercial gateway in
// the hosted gateway and the single-process runtime in go/wolveflow_memory both
// register it.
type Server struct {
	services_pb.UnimplementedFrontendServiceServer

	workflowStateStore services_pb.WorkflowStateServiceClient
	eventStore         services_pb.EventServiceClient
	eventProcessor     services_pb.EventProcessorClient
	idGeneratorStore   services_pb.IdGeneratorServiceClient
	configurationStore services_pb.ConfigurationServiceClient
	stateEnginePicker  StateEnginePicker
	rateLimitClient    services_pb.RateLimitServiceClient
	rejectDurable      bool

	log *zap.SugaredLogger
}

// NewServer creates the workflow API server.
func NewServer(p Params) *Server {
	return &Server{
		workflowStateStore: p.WorkflowStateStore,
		eventStore:         p.EventStore,
		eventProcessor:     p.EventProcessor,
		idGeneratorStore:   p.IdGeneratorStore,
		configurationStore: p.ConfigurationStore,
		stateEnginePicker:  p.StateEnginePicker,
		rateLimitClient:    p.RateLimitClient,
		rejectDurable:      p.RejectDurable,
		log:                logger.S(),
	}
}

// Trigger implements the FrontendService.Trigger RPC method.
// It creates a new workflow instance, stores the workflow state, and triggers the first steps.
func (s *Server) Trigger(ctx context.Context, req *services_pb.TriggerWorkflowRequest) (*services_pb.TriggerWorkflowResponse, error) {
	s.log.Infof("Received workflow trigger request")

	// Validate required dependencies
	if s.idGeneratorStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "id generator store not configured")
	}
	if s.workflowStateStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "workflow state store not configured")
	}

	// Step 1: Validate and load the workflow configuration
	workflowCfg, err := s.getWorkflowConfiguration(ctx, req)
	if err != nil {
		s.log.Errorf("Failed to get workflow configuration: %v", err)
		return nil, status.Errorf(codes.InvalidArgument, "failed to get workflow configuration: %v", err)
	}

	s.log.Infof("Triggering workflow with configuration: %s (id: %s, durable: %v)", workflowCfg.Name(), workflowCfg.Id(), workflowCfg.IsDurable())

	if s.rejectDurable && workflowCfg.IsDurable() {
		return nil, status.Errorf(codes.FailedPrecondition,
			"workflow %q requires durable execution (is_durable=true), which this runtime does not provide: "+
				"run state is in memory and lost on restart. Set is_durable=false to run it here, "+
				"or run it on a runtime with durable execution", workflowCfg.Id())
	}

	// All store calls go through the same clients. When the backend is the
	// durable store it routes durable vs non-durable internally.
	workflowStateStore := s.workflowStateStore
	eventStore := s.eventStore

	// Step 2: Generate a unique workflow ID
	idResp, err := s.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		s.log.Errorf("Failed to generate workflow ID: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to generate workflow ID: %v", err)
	}
	workflowId := idResp.GetId()

	// Step 3: Create the workflow state
	nowMillis := time.Now().UnixMilli()

	// Initialize step 0 (entry step) with completed status
	entryStepState := &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: fmt.Sprintf("%s-entry", workflowId),
		Mtime:   nowMillis,
	}

	// Capture trace ID for UI linking
	var traceID string
	sc := trace.SpanContextFromContext(ctx)
	s.log.Infof("Trigger: span context IsValid=%v HasTraceID=%v IsRemote=%v traceID=%s", sc.IsValid(), sc.HasTraceID(), sc.IsRemote(), sc.TraceID().String())
	if sc.HasTraceID() {
		traceID = sc.TraceID().String()
	}

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: workflowCfg.Id(),
		Steps: map[uint32]*model_pb.StepState{
			0: entryStepState,
		},
		Ctime:   nowMillis,
		Mtime:   nowMillis,
		Status:  model_pb.WorkflowState_PENDING,
		TraceId: traceID,
	}

	// Set user/org identity from JWT claims
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Unauthenticated, "tenant required: %v", err)
	}
	workflowState.UserId = tenant.UserId
	workflowState.OrgId = tenant.OrgId

	// Rate limit check for workflow triggers
	if s.rateLimitClient != nil {
		rlResp, rlErr := s.rateLimitClient.Allow(ctx, &services_pb.AllowRequest{
			OrgId:    tenant.OrgId,
			Resource: "workflow_triggers",
			Tokens:   1,
		})
		if rlErr != nil {
			s.log.Warnf("Rate limit check failed (allowing): %v", rlErr)
		} else if !rlResp.GetAllowed() {
			return nil, status.Errorf(codes.ResourceExhausted, "rate limit exceeded for workflow_triggers, retry after %.1fs", rlResp.GetRetryAfterSeconds())
		}
	}

	// Step 4: Create and store the entry event for step 0
	// Entrypoint fields are placed directly in the entry event (no "entrypoint" wrapper).
	// Downstream steps access them as inputs.entry.<field> instead of inputs.entry.entrypoint.<field>.
	entryEventPayloadMap := make(map[string]interface{})
	if req.GetEntrypoint() != nil {
		entryEventPayloadMap = req.GetEntrypoint().AsMap()
	}

	entryEventPayload, err := structpb.NewStruct(entryEventPayloadMap)
	if err != nil {
		s.log.Errorf("Failed to create entry event payload: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to create entry event payload: %v", err)
	}

	entryEvent := &model_pb.Event{
		EventId: fmt.Sprintf("%s-entry", workflowId),
		Event:   entryEventPayload,
		Ctime:   uint64(nowMillis),
	}

	// Store the entry event
	if eventStore != nil {
		if _, err := eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: entryEvent}); err != nil {
			s.log.Warnf("Failed to store entry event (may continue): %v", err)
		}
	}

	// Step 5: Persist the workflow state
	if _, err := workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: workflowState,
		Intermediate:  false,
	}); err != nil {
		s.log.Errorf("Failed to persist workflow state: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to persist workflow state: %v", err)
	}

	// Step 6: Trigger the first steps (those that depend on step 0)
	if err := s.triggerNextSteps(ctx, workflowCfg, workflowState, workflowStateStore, 0, nowMillis, entryEventPayload); err != nil {
		s.log.Errorf("Failed to trigger first steps: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to trigger first steps: %v", err)
	}

	s.log.Infof("Created workflow with ID: %s", workflowId)

	// Warm the owning state engine so its liveness watchdog covers the
	// just-dispatched fan-out steps even if no completion ever arrives. The
	// entry event is already COMPLETED, so this is a no-op update whose only
	// effect is loading the workflow into the engine's cache (which arms
	// deadlines for in-flight steps). Best-effort.
	if s.stateEnginePicker != nil {
		if se := s.stateEnginePicker(workflowId); se != nil {
			warmCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if _, err := se.HandleEventStateUpdate(warmCtx, &services_pb.HandleEventStateUpdateRequest{
				EventState: &model_pb.EventState{
					EventId:    entryStepState.GetEventId(),
					WorkflowId: workflowId,
					StepId:     0,
				},
			}); err != nil {
				s.log.Warnf("Failed to warm state engine watchdog for workflow %s: %v", workflowId, err)
			}
			cancel()
		}
	}

	metrics.RecordWorkflowTriggered(tenant.OrgId)

	return &services_pb.TriggerWorkflowResponse{
		WorkflowId: workflowId,
	}, nil
}

// StreamWorkflowState implements the FrontendService.StreamWorkflowState server-streaming RPC.
// It polls storage_memory for workflow state changes and streams updates to the client.
func (s *Server) StreamWorkflowState(req *services_pb.StreamWorkflowStateRequest, stream services_pb.FrontendService_StreamWorkflowStateServer) error {
	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	s.log.Infof("StreamWorkflowState started for workflow: %s", workflowID)

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	ctx := stream.Context()
	var lastMtime int64 = -1 // Start at -1 so the first state (even mtime=0) is always sent

	consecutiveErrors := 0
	const maxConsecutiveErrors = 10

	for {
		select {
		case <-ctx.Done():
			s.log.Infof("StreamWorkflowState closed for workflow: %s", workflowID)
			return nil

		case <-ticker.C:
			resp, err := s.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
				WorkflowId: workflowID,
			})
			if err != nil {
				consecutiveErrors++
				s.log.Warnf("Error fetching workflow state for %s (%d/%d): %v", workflowID, consecutiveErrors, maxConsecutiveErrors, err)
				if consecutiveErrors >= maxConsecutiveErrors {
					return status.Errorf(codes.Internal, "too many consecutive errors fetching workflow state: %v", err)
				}
				continue
			}
			consecutiveErrors = 0

			state := resp.GetWorkflowState()
			if state == nil {
				continue
			}

			if state.Mtime > lastMtime {
				lastMtime = state.Mtime
				if err := stream.Send(&services_pb.StreamWorkflowStateResponse{
					WorkflowState: state,
				}); err != nil {
					return err
				}
			}
		}
	}
}

// ListWorkflows returns workflows with cursor-based pagination.
func (s *Server) ListWorkflows(ctx context.Context, req *services_pb.ListWorkflowsRequest) (*services_pb.ListWorkflowsResponse, error) {
	if s.workflowStateStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "workflow state store not configured")
	}

	resp, err := s.workflowStateStore.ListWorkflowStates(ctx, &services_pb.ListWorkflowStatesRequest{
		PageSize:  req.GetPageSize(),
		PageToken: req.GetPageToken(),
	})
	if err != nil {
		s.log.Errorf("Failed to list workflow states: %v", err)
		return nil, status.Errorf(codes.Internal, "failed to list workflows: %v", err)
	}

	return &services_pb.ListWorkflowsResponse{
		Workflows:     resp.GetWorkflowStates(),
		NextPageToken: resp.GetNextPageToken(),
	}, nil
}

// GetWorkflow returns a workflow by ID.
func (s *Server) GetWorkflow(ctx context.Context, req *services_pb.GetWorkflowRequest) (*services_pb.GetWorkflowResponse, error) {
	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	if s.workflowStateStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "workflow state store not configured")
	}

	resp, err := s.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: workflowID,
	})
	if err != nil {
		s.log.Errorf("Failed to get workflow state for %s: %v", workflowID, err)
		return nil, status.Errorf(codes.NotFound, "workflow not found: %s", workflowID)
	}

	return &services_pb.GetWorkflowResponse{
		WorkflowState: resp.GetWorkflowState(),
	}, nil
}

// CancelWorkflow cancels a running workflow by delegating to StateEngine.PauseWorkflow with cancel_processing=true.
func (s *Server) CancelWorkflow(ctx context.Context, req *services_pb.CancelWorkflowRequest) (*services_pb.CancelWorkflowResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	picker := s.stateEnginePicker
	if picker == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine not configured")
	}
	stateEngine := picker(workflowID)
	if stateEngine == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine picker returned nil for workflow %s", workflowID)
	}

	reason := req.GetReason()
	if reason == "" {
		reason = "Cancelled by user"
	}

	resp, err := stateEngine.PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowID,
		Reason:           reason,
		CancelProcessing: true,
	})
	if err != nil {
		s.log.Errorf("Failed to cancel workflow %s: %v", workflowID, err)
		return nil, status.Errorf(codes.Internal, "failed to cancel workflow: %v", err)
	}

	s.log.Infof("Cancelled workflow %s", workflowID)
	return &services_pb.CancelWorkflowResponse{
		WorkflowState: resp.GetWorkflowState(),
	}, nil
}

// PauseWorkflow halts activation of new steps without ending the run. Unlike
// CancelWorkflow it leaves in-flight processing alone (cancel_processing=false),
// so steps already dispatched finish and their results are kept; the workflow
// just stops advancing past them until ResumeWorkflow is called.
func (s *Server) PauseWorkflow(ctx context.Context, req *services_pb.PauseWorkflowRequest) (*services_pb.PauseWorkflowResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	// The request type is shared with StateEngineService, so it carries
	// cancel_processing. Honouring it here would make pause a second spelling
	// of cancel; silently dropping it would strand a caller who set it. Reject.
	if req.GetCancelProcessing() {
		return nil, status.Errorf(codes.InvalidArgument,
			"cancel_processing is not supported on pause; use CancelWorkflow to stop in-flight processing")
	}

	picker := s.stateEnginePicker
	if picker == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine not configured")
	}
	stateEngine := picker(workflowID)
	if stateEngine == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine picker returned nil for workflow %s", workflowID)
	}

	reason := req.GetReason()
	if reason == "" {
		reason = "Paused by user"
	}

	resp, err := stateEngine.PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowID,
		Reason:           reason,
		CancelProcessing: false,
	})
	if err != nil {
		s.log.Errorf("Failed to pause workflow %s: %v", workflowID, err)
		return nil, status.Errorf(codes.Internal, "failed to pause workflow: %v", err)
	}

	s.log.Infof("Paused workflow %s", workflowID)
	return &services_pb.PauseWorkflowResponse{
		WorkflowState: resp.GetWorkflowState(),
	}, nil
}

// ResumeWorkflow returns a paused workflow to IN_PROGRESS and activates any
// steps whose inputs were satisfied while it was paused.
func (s *Server) ResumeWorkflow(ctx context.Context, req *services_pb.ResumeWorkflowRequest) (*services_pb.ResumeWorkflowResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	picker := s.stateEnginePicker
	if picker == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine not configured")
	}
	stateEngine := picker(workflowID)
	if stateEngine == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "state engine picker returned nil for workflow %s", workflowID)
	}

	resp, err := stateEngine.ResumeWorkflow(ctx, &services_pb.ResumeWorkflowRequest{
		WorkflowId: workflowID,
	})
	if err != nil {
		s.log.Errorf("Failed to resume workflow %s: %v", workflowID, err)
		return nil, status.Errorf(codes.Internal, "failed to resume workflow: %v", err)
	}

	s.log.Infof("Resumed workflow %s", workflowID)
	return &services_pb.ResumeWorkflowResponse{
		WorkflowState: resp.GetWorkflowState(),
	}, nil
}

// RetryWorkflow re-triggers a workflow with the same configuration.
func (s *Server) RetryWorkflow(ctx context.Context, req *services_pb.RetryWorkflowRequest) (*services_pb.RetryWorkflowResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowID := req.GetWorkflowId()
	if workflowID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "workflow_id is required")
	}

	if s.workflowStateStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "workflow state store not configured")
	}

	// Get the original workflow state to find its config
	stateResp, err := s.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: workflowID,
	})
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "workflow not found: %s", workflowID)
	}

	cfgID := stateResp.GetWorkflowState().GetWorkflowCfgId()
	if cfgID == "" {
		return nil, status.Errorf(codes.FailedPrecondition, "workflow %s has no configuration ID", workflowID)
	}

	// Re-trigger with the same config
	triggerResp, err := s.Trigger(ctx, &services_pb.TriggerWorkflowRequest{
		Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfgId{
			WorkflowCfgId: cfgID,
		},
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to retry workflow: %v", err)
	}

	s.log.Infof("Retried workflow %s as new workflow %s", workflowID, triggerResp.GetWorkflowId())
	return &services_pb.RetryWorkflowResponse{
		WorkflowId: triggerResp.GetWorkflowId(),
	}, nil
}

// GetEvent returns an event by ID, proxying to the event store.
func (s *Server) GetEvent(ctx context.Context, req *services_pb.GetEventRequest) (*services_pb.GetEventResponse, error) {
	eventID := req.GetEventId()
	if eventID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "event_id is required")
	}

	if s.eventStore == nil {
		return nil, status.Errorf(codes.FailedPrecondition, "event store not configured")
	}

	resp, err := s.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{
		EventId: eventID,
	})
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "event not found: %s", eventID)
	}

	return &services_pb.GetEventResponse{
		Event: resp.GetEvent(),
	}, nil
}

// getWorkflowConfiguration retrieves or validates the workflow configuration from the request.
func (s *Server) getWorkflowConfiguration(ctx context.Context, req *services_pb.TriggerWorkflowRequest) (*configs.Workflow, error) {
	// Case 1: Inline workflow configuration provided
	if req.GetWorkflowCfg() != nil {
		workflowCfgProto := req.GetWorkflowCfg()

		// If ID is not provided, auto-generate one
		if workflowCfgProto.GetId() == "" {
			idResp, err := s.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
			if err != nil {
				return nil, fmt.Errorf("failed to generate workflow config ID: %w", err)
			}
			workflowCfgProto.Id = idResp.GetId()
			s.log.Infof("Auto-generated workflow config ID: %s", workflowCfgProto.Id)
		} else {
			// ID was provided - check if it already exists
			if s.configurationStore != nil {
				cfgResp, err := s.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
					WorkflowCfgId: workflowCfgProto.GetId(),
				})
				if err == nil {
					// Configuration already exists - reuse it
					s.log.Infof("Reusing existing workflow configuration: %s", workflowCfgProto.GetId())
					workflowCfgProto = cfgResp.GetWorkflowCfg()
				}
				// Error means not found - continue to create it
			}
		}

		// Set type to STATIC for configs stored via frontend
		workflowCfgProto.Type = &model_pb.Workflow_Static_{Static: &model_pb.Workflow_Static{}}

		// Validate by building the workflow with processor_id references
		// resolved. NewWorkflowResolved does not modify the proto, so the
		// configuration stored below keeps its references rather than a frozen
		// copy of each processor — which is what previously carried the owning
		// team's materialized secrets into this configuration row.
		workflowCfg, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, s.configurationStore)
		if err != nil {
			return nil, fmt.Errorf("invalid inline workflow configuration: %w", err)
		}

		// Store the configuration if configuration store is available
		if s.configurationStore != nil {
			_, err := s.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
				WorkflowCfg: workflowCfgProto,
			})
			if err != nil {
				return nil, fmt.Errorf("failed to store workflow configuration: %w", err)
			}
		}

		return workflowCfg, nil
	}

	// Case 2: Workflow configuration ID provided
	if req.GetWorkflowCfgId() != "" {
		if s.configurationStore == nil {
			return nil, fmt.Errorf("configuration store not configured")
		}

		cfgResp, err := s.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
			WorkflowCfgId: req.GetWorkflowCfgId(),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to get workflow configuration: %w", err)
		}

		workflowCfgProto := cfgResp.GetWorkflowCfg()
		if workflowCfgProto == nil {
			return nil, fmt.Errorf("workflow configuration not found: %s", req.GetWorkflowCfgId())
		}

		// Resolve processor_id references to inline processor definitions
		workflowCfg, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, s.configurationStore)
		if err != nil {
			return nil, fmt.Errorf("failed to create workflow config: %w", err)
		}

		return workflowCfg, nil
	}

	return nil, fmt.Errorf("either workflow_cfg or workflow_cfg_id must be provided")
}

// triggerNextSteps enqueues events for steps that depend on the completed step.
// The workflowStateStore parameter determines where state is persisted (memory or durable).
func (s *Server) triggerNextSteps(ctx context.Context, workflowCfg *configs.Workflow, workflowState *model_pb.WorkflowState, workflowStateStore services_pb.WorkflowStateServiceClient, completedStepId uint32, eventTime int64, entryPayload *structpb.Struct) error {
	// Get next steps that depend on the completed step
	nextSteps, err := workflowCfg.StepsByInput(completedStepId)
	if err != nil {
		// No next steps - this is fine for result steps
		return nil
	}

	// Two phases: activate every ready step and persist the fully-activated
	// state ONCE, then dispatch the events. Dispatching per step while later
	// siblings are still unpersisted lets a fast step complete against a
	// store snapshot that doesn't yet show its siblings as activated — the
	// state engine then rejects those siblings' completions as
	// "not in progress" and the run stalls before fan-in.
	type pendingDispatch struct {
		event      *model_pb.Event
		eventState *model_pb.EventState
	}
	var dispatches []pendingDispatch

	for _, nextStepId := range nextSteps {
		// Create or get step state
		nextStepState, exists := workflowState.Steps[nextStepId]
		if !exists {
			nextStepState = &model_pb.StepState{
				StepId: nextStepId,
				Status: model_pb.StepState_PENDING_INPUTS,
				Mtime:  eventTime,
			}
			workflowState.Steps[nextStepId] = nextStepState
		}

		if nextStepState.Status == model_pb.StepState_COMPLETED ||
			nextStepState.Status == model_pb.StepState_EVENT_IN_PROGRESS {
			continue
		}

		// Fan-in check: only trigger if ALL input steps are completed
		nextStepCfg, err := workflowCfg.StepById(nextStepId)
		if err != nil {
			return fmt.Errorf("failed to get step config for step %d: %w", nextStepId, err)
		}
		allReady := true
		for _, inputId := range nextStepCfg.Inputs() {
			inputState, exists := workflowState.Steps[inputId]
			if !exists || inputState.Status != model_pb.StepState_COMPLETED {
				allReady = false
				break
			}
		}
		if !allReady {
			s.log.Debugf("Step %d not ready: waiting for all inputs to complete", nextStepId)
			continue
		}

		// Generate event ID
		idResp, err := s.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
		if err != nil {
			return fmt.Errorf("failed to generate event id for step %d: %w", nextStepId, err)
		}
		eventId := idResp.GetId()

		// Get the completed step's name for the inputs map key
		completedStep, err := workflowCfg.StepById(completedStepId)
		if err != nil {
			return fmt.Errorf("failed to get step configuration for completed step %d: %w", completedStepId, err)
		}

		// Create flat event payload matching WolveflowRequest proto structure
		eventPayloadStruct, err := structpb.NewStruct(map[string]interface{}{
			"workflowId": workflowState.GetWorkflowId(),
			"stepId":     nextStepId,
			"inputs": map[string]interface{}{
				completedStep.Name(): entryPayload.AsMap(),
			},
		})
		if err != nil {
			return fmt.Errorf("failed to create event payload for step %d: %w", nextStepId, err)
		}

		// Create Event
		event := &model_pb.Event{
			EventId: eventId,
			Event:   eventPayloadStruct,
			Ctime:   uint64(time.Now().UnixMilli()),
		}

		// Create EventState
		// Note: WorkflowCfgId is intentionally NOT set here - it should only be set
		// when a lambda returns a sub-workflow to trigger, not to track the current workflow's config
		eventState := &model_pb.EventState{
			EventId:    eventId,
			WorkflowId: workflowState.GetWorkflowId(),
			StepId:     nextStepId,
			Mtime:      eventTime,
		}

		// Update step state
		nextStepState.Status = model_pb.StepState_EVENT_IN_PROGRESS
		nextStepState.EventId = eventId
		nextStepState.Mtime = eventTime

		// Transition workflow to IN_PROGRESS
		workflowState.Status = model_pb.WorkflowState_IN_PROGRESS
		workflowState.Mtime = eventTime

		dispatches = append(dispatches, pendingDispatch{event: event, eventState: eventState})
	}

	if len(dispatches) == 0 {
		return nil
	}

	// Persist the fully-activated workflow state before any event dispatch.
	if _, err := workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: workflowState,
		Intermediate:  false,
	}); err != nil {
		return fmt.Errorf("failed to persist workflow state after activating steps: %w", err)
	}

	for _, d := range dispatches {
		if s.eventProcessor != nil {
			if _, err := s.eventProcessor.ProcessEvent(ctx, &services_pb.ProcessEventRequest{
				Event:      d.event,
				EventState: d.eventState,
			}); err != nil {
				return fmt.Errorf("failed to enqueue event for step %d: %w", d.eventState.GetStepId(), err)
			}
		}
		s.log.Infof("Triggered step %d with event %s for workflow %s",
			d.eventState.GetStepId(), d.eventState.GetEventId(), workflowState.GetWorkflowId())
	}

	return nil
}
