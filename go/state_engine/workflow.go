// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"

	"go.uber.org/zap"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	// EntryStepId is the ID of the implicit entry step in every workflow.
	// This step represents the workflow trigger and is always completed when a workflow starts.
	EntryStepId uint32 = 0
)

// WorkflowState manages the execution state of a workflow instance.
// It provides thread-safe operations for workflow progression, handling event updates,
// triggering sub-workflows, and managing step state transitions.
//
// The WorkflowState encapsulates:
//   - The workflow execution state (proto) including all step states
//   - Workflow configuration defining the workflow structure
//   - Dependencies for persistence (workflowStateStore), event management (eventStore),
//     ID generation (idGeneratorStore), and configuration loading (configurationStore)
//
// Thread Safety:
// All public methods that modify state are protected by a mutex to ensure
// concurrent calls are serialized and state remains consistent.
type WorkflowState struct {
	proto *model_pb.WorkflowState

	// concurrency control to allow a single update at a time.
	mu sync.Mutex

	// workflow configuration.
	workflowCfg *configs.Workflow

	// logging.
	log *zap.SugaredLogger

	// Store interfaces required to perform state management (gRPC client interfaces).
	workflowStateStore services_pb.WorkflowStateServiceClient
	eventStore         services_pb.EventServiceClient
	eventProcessor     services_pb.EventProcessorClient
	idGeneratorStore   services_pb.IdGeneratorServiceClient
	configurationStore services_pb.ConfigurationServiceClient

	// stateEnginePicker resolves a state-engine client for the given
	// workflow_id (sharded deployments route the parent notification to
	// the shard that owns the parent). nil falls back to the direct-load
	// path used by unit tests.
	stateEnginePicker StateEnginePicker

	// tenantMD carries tenant metadata for gRPC calls made by this workflow state.
	tenantMD metadata.MD

	// spanCtx carries the OpenTelemetry span context so downstream gRPC calls
	// (e.g., dispatching step 2 after step 1 completes) stay in the same trace.
	spanCtx context.Context

	// cacheWorkflow registers a newly created sub-workflow in the service cache.
	cacheWorkflow func(workflowId string, ws *WorkflowState)

	// armedDeadlines tracks, per step, the event id a liveness deadline is
	// currently armed for, so repeated arm passes don't stack timers.
	armedDeadlines map[uint32]string
}

// tenantCtx returns a context with tenant metadata so that downstream gRPC calls
// (via ForwardTenantInterceptor) can forward tenant info. Prefers the stored
// TenantMD from params; falls back to the proto's org_id/user_id.
// SetSpanContext sets the OpenTelemetry span context for trace propagation.
func (w *WorkflowState) SetSpanContext(ctx context.Context) {
	w.spanCtx = ctx
}

func (w *WorkflowState) tenantCtx() context.Context {
	ctx := context.Background()
	if w.spanCtx != nil {
		// Detach from the inbound request's cancellation chain: state-engine
		// spawns goroutines (processor-less step dispatch at line ~987) that
		// outlive the RPC whose ctx was stored in spanCtx. Cancellation would
		// race with those goroutines and surface as "context canceled" errors
		// on downstream calls like SetWorkflowConfiguration. WithoutCancel
		// keeps span / values / metadata but cuts the cancel propagation.
		ctx = context.WithoutCancel(w.spanCtx)
	}
	if w.tenantMD != nil {
		return metadata.NewIncomingContext(ctx, w.tenantMD)
	}
	if w.proto != nil && w.proto.OrgId != "" {
		md := metadata.Pairs(auth.HeaderOrgID, w.proto.OrgId, auth.HeaderUserID, w.proto.UserId)
		return metadata.NewIncomingContext(ctx, md)
	}
	return ctx
}

// WorkflowStateParams contains dependencies required to create or load a WorkflowState.
// All fields are required for proper workflow state management.
//
// Fields:
//   - WorkflowStateStore: Interface for persisting and loading workflow states
//   - EventStore: Interface for storing events and event state
//   - EventProcessor: Interface for processing events
//   - IdGeneratorStore: Interface for generating unique IDs for workflows and events
//   - ConfigurationStore: Interface for loading workflow configurations
type WorkflowStateParams struct {
	WorkflowStateStore services_pb.WorkflowStateServiceClient
	EventStore         services_pb.EventServiceClient
	EventProcessor     services_pb.EventProcessorClient
	IdGeneratorStore   services_pb.IdGeneratorServiceClient
	ConfigurationStore services_pb.ConfigurationServiceClient
	StateEnginePicker  StateEnginePicker

	// TenantMD carries tenant metadata (x-org-id, x-user-id) from the original
	// request context so that async/background operations can forward it.
	TenantMD metadata.MD

	// CacheWorkflow is an optional callback to register newly created
	// sub-workflows in the service cache. This ensures concurrent
	// HandleEventStateUpdate calls operate on the same WorkflowState
	// instance rather than each loading a separate copy from storage.
	CacheWorkflow func(workflowId string, ws *WorkflowState)
}

// loadWorkflowConfig loads a workflow configuration by ID from the configuration store.
// This is a helper function to eliminate duplicated configuration loading logic.
func loadWorkflowConfig(ctx context.Context, configStore services_pb.ConfigurationServiceClient, workflowCfgId string) (*configs.Workflow, error) {
	if configStore == nil {
		return nil, fmt.Errorf("configuration store is required to load workflow configuration")
	}

	cfgResp, err := configStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: workflowCfgId})
	if err != nil {
		return nil, fmt.Errorf("failed to load workflow configuration %v: %w", workflowCfgId, err)
	}

	workflowCfgProto := cfgResp.GetWorkflowCfg()
	if workflowCfgProto == nil {
		return nil, fmt.Errorf("workflow configuration %v not found", workflowCfgId)
	}

	workflowCfg, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, configStore)
	if err != nil {
		return nil, fmt.Errorf("failed to create workflow config from proto: %w", err)
	}

	return workflowCfg, nil
}

// params returns a WorkflowStateParams struct from this WorkflowState's dependencies.
// This is useful when creating child workflows that need the same dependencies.
func (w *WorkflowState) params() WorkflowStateParams {
	return WorkflowStateParams{
		WorkflowStateStore: w.workflowStateStore,
		EventStore:         w.eventStore,
		EventProcessor:     w.eventProcessor,
		IdGeneratorStore:   w.idGeneratorStore,
		ConfigurationStore: w.configurationStore,
		StateEnginePicker:  w.stateEnginePicker,
		TenantMD:           w.tenantMD,
		CacheWorkflow:      w.cacheWorkflow,
	}
}

// logError logs an error and returns it. This helper reduces boilerplate for the common
// pattern of logging an error before returning it.
func (w *WorkflowState) logError(format string, args ...interface{}) error {
	err := fmt.Errorf(format, args...)
	w.log.Error(err.Error())
	return err
}

// workflowId returns the workflow ID for logging convenience.
func (w *WorkflowState) workflowId() string {
	if w.proto == nil {
		return "<nil>"
	}
	return w.proto.GetWorkflowId()
}

// checkAndUpdateCompletionStatus checks if the workflow has completed (all result steps done)
// and updates the status accordingly. Returns true if workflow transitioned to COMPLETED.
func (w *WorkflowState) checkAndUpdateCompletionStatus() bool {
	if w.proto.Status == model_pb.WorkflowState_IN_PROGRESS && IsWorkflowCompleted(w.workflowCfg, w.proto) {
		w.proto.Status = model_pb.WorkflowState_COMPLETED
		w.log.Infof("workflow %v completed (all result steps done)", w.workflowId())
		metrics.RecordWorkflowCompleted()
		return true
	}
	return false
}

// notifyParentIfNeeded checks if this workflow is a sub-workflow (has a parent) and if it
// has completed. If so, it notifies the parent workflow of the completion so the parent
// can transition the corresponding step from WORKFLOW_IN_PROGRESS to COMPLETED and trigger
// any downstream steps.
func (w *WorkflowState) notifyParentIfNeeded() error {
	// Only notify if workflow completed and has a parent
	if w.proto.Status != model_pb.WorkflowState_COMPLETED {
		return nil
	}

	parentWorkflowId := w.proto.GetParentWorkflowId()
	if parentWorkflowId == "" {
		return nil
	}

	w.log.Infof("workflow %v completed, notifying parent workflow %v", w.workflowId(), parentWorkflowId)

	ctx := w.tenantCtx()

	// When a picker is available, route through the state engine's gRPC
	// service so the cached WorkflowState for the parent is used — in a
	// sharded deployment the picker resolves to the shard that owns the
	// parent workflow. This avoids creating a separate WorkflowState that
	// would compete with the cached instance and cause stale state issues.
	if w.stateEnginePicker != nil {
		if seClient := w.stateEnginePicker(parentWorkflowId); seClient != nil {
			_, err := seClient.HandleSubWorkflowStateUpdate(ctx, &services_pb.HandleSubWorkflowStateUpdateRequest{
				SubWorkflowState: w.proto,
			})
			if err != nil {
				return w.logError("workflow %v failed to notify parent %v via state engine: %v",
					w.workflowId(), parentWorkflowId, err)
			}
			return nil
		}
	}

	// Fallback: create a separate WorkflowState for the parent (used when
	// no state engine client is configured, e.g., in unit tests).
	parentResp, err := w.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: parentWorkflowId,
	})
	if err != nil {
		return w.logError("workflow %v failed to get parent workflow %v: %v", w.workflowId(), parentWorkflowId, err)
	}

	parentState := parentResp.GetWorkflowState()
	if parentState == nil {
		return w.logError("workflow %v parent workflow %v not found", w.workflowId(), parentWorkflowId)
	}

	cfgResp, err := w.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: parentState.GetWorkflowCfgId(),
	})
	if err != nil {
		return w.logError("workflow %v failed to get parent workflow config %v: %v",
			w.workflowId(), parentState.GetWorkflowCfgId(), err)
	}

	parentCfgProto := cfgResp.GetWorkflowCfg()
	parentCfg, err := configs.NewWorkflowResolved(ctx, parentCfgProto, w.configurationStore)
	if err != nil {
		return w.logError("workflow %v failed to load parent workflow config: %v", w.workflowId(), err)
	}

	parentWorkflow := &WorkflowState{
		proto:              parentState,
		workflowCfg:        parentCfg,
		workflowStateStore: w.workflowStateStore,
		eventStore:         w.eventStore,
		eventProcessor:     w.eventProcessor,
		idGeneratorStore:   w.idGeneratorStore,
		configurationStore: w.configurationStore,
		stateEnginePicker:  w.stateEnginePicker,
		log:                w.log,
	}

	// Notify parent of sub-workflow completion
	return parentWorkflow.HandleSubWorkflowStateUpdate(w.proto)
}

// isPaused returns true if the workflow is currently paused.
func (w *WorkflowState) isPaused() bool {
	return w.proto.Status == model_pb.WorkflowState_PAUSED
}

// Pause pauses an in-progress workflow. In-progress steps and sub-workflows continue
// to completion, but no new steps will be activated until the workflow is resumed.
// Returns an error if the workflow is not in IN_PROGRESS state.
func (w *WorkflowState) Pause(reason string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.proto.Status != model_pb.WorkflowState_IN_PROGRESS {
		return w.logError("workflow %v cannot be paused: current status is %v, expected IN_PROGRESS",
			w.workflowId(), w.proto.Status)
	}

	w.proto.Status = model_pb.WorkflowState_PAUSED
	w.proto.Mtime = time.Now().UnixMilli()

	if err := w.PersistState(false); err != nil {
		// Revert status on persist failure
		w.proto.Status = model_pb.WorkflowState_IN_PROGRESS
		return w.logError("workflow %v failed to persist paused state: %v", w.workflowId(), err)
	}

	if reason != "" {
		w.log.Infof("workflow %v paused: %v", w.workflowId(), reason)
	} else {
		w.log.Infof("workflow %v paused", w.workflowId())
	}

	return nil
}

// Resume resumes a paused workflow. This transitions the workflow back to IN_PROGRESS
// and activates any steps that have all their inputs ready.
// Returns an error if the workflow is not in PAUSED state.
func (w *WorkflowState) Resume() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.proto.Status != model_pb.WorkflowState_PAUSED {
		return w.logError("workflow %v cannot be resumed: current status is %v, expected PAUSED",
			w.workflowId(), w.proto.Status)
	}

	w.proto.Status = model_pb.WorkflowState_IN_PROGRESS
	w.proto.Mtime = time.Now().UnixMilli()

	w.log.Infof("workflow %v resumed, activating pending steps", w.workflowId())

	// Activate any steps that were waiting to be started when the workflow was paused
	if err := w.activatePendingSteps(); err != nil {
		// Revert status on activation failure
		w.proto.Status = model_pb.WorkflowState_PAUSED
		return w.logError("workflow %v failed to activate pending steps on resume: %v", w.workflowId(), err)
	}

	// Check if workflow completed while paused (all result steps may have finished)
	w.checkAndUpdateCompletionStatus()

	if err := w.PersistState(false); err != nil {
		return w.logError("workflow %v failed to persist resumed state: %v", w.workflowId(), err)
	}

	// Notify parent workflow if this sub-workflow just completed
	if err := w.notifyParentIfNeeded(); err != nil {
		return err
	}

	return nil
}

// activatePendingSteps finds and activates all steps that have completed inputs but haven't started yet.
// This is called during Resume to catch up on any steps that should have been activated while paused.
func (w *WorkflowState) activatePendingSteps() error {
	eventTime := time.Now().UnixMilli()

	// Find all steps that are ready to be activated (all inputs completed, step is pending)
	for stepId, stepState := range w.proto.Steps {
		if stepState.Status != model_pb.StepState_COMPLETED {
			continue
		}

		// This step is completed - check if any downstream steps need activation
		if err := w.activateNextSteps(stepId, eventTime, stepState.EventId, "resume activation"); err != nil {
			return err
		}
	}

	return nil
}

// NewWorkflowState creates a new workflow execution instance from a workflow configuration.
// This initializes a fresh workflow state with no step executions.
//
// The created workflow will have:
//   - A unique workflow ID (generated via params.IdGeneratorStore)
//   - Creation and modification timestamps set to current time
//   - An empty step state map (steps will be created on-demand during execution)
//   - A reference to the workflow configuration ID
//
// Parameters:
//   - workflowCfg: The workflow configuration defining the workflow structure
//   - params: Dependencies required for workflow state management
//
// Returns:
//   - A new WorkflowState instance ready for execution
//
// Note: The returned WorkflowState is not persisted. Call PersistState() to save it.
func NewWorkflowState(workflowCfg *configs.Workflow, params WorkflowStateParams) *WorkflowState {
	ctx := context.Background()
	if params.TenantMD != nil {
		ctx = metadata.NewIncomingContext(ctx, params.TenantMD)
	}
	nowMillis := time.Now().UnixMilli()

	// Generate workflow ID using proto service interface
	idResp, _ := params.IdGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
	workflowId := idResp.GetId()

	// Initialize entry step with completed status - represents the workflow trigger
	entryStepState := &model_pb.StepState{
		StepId:  EntryStepId,
		Status:  model_pb.StepState_COMPLETED,
		EventId: fmt.Sprintf("%s-entry", workflowId),
		Mtime:   nowMillis,
	}

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: workflowCfg.Id(),
		Steps: map[uint32]*model_pb.StepState{
			EntryStepId: entryStepState,
		},
		Ctime:  nowMillis,
		Mtime:  nowMillis,
		Status: model_pb.WorkflowState_PENDING, // initial state
	}

	// Create and store entry event for the entry step
	entryEventPayload, _ := structpb.NewStruct(map[string]interface{}{
		"workflow_id": workflowId,
		"step_id":     EntryStepId,
	})
	entryEvent := &model_pb.Event{
		EventId: fmt.Sprintf("%s-entry", workflowId),
		Event:   entryEventPayload,
		Ctime:   uint64(nowMillis),
		// Stamp workflow_cfg_id so persistence-service's event router
		// lands this event in durable storage for durable workflows. Without
		// it routing falls through to memory.
		Workflow: &model_pb.Event_WorkflowCfgId{
			WorkflowCfgId: workflowCfg.Id(),
		},
	}

	// Store the entry event if eventStore is available
	if params.EventStore != nil {
		_, _ = params.EventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: entryEvent}) // Ignore error
	}

	ws := &WorkflowState{
		proto:              workflowState,
		workflowCfg:        workflowCfg,
		log:                logger.S(),
		workflowStateStore: params.WorkflowStateStore,
		eventStore:         params.EventStore,
		eventProcessor:     params.EventProcessor,
		idGeneratorStore:   params.IdGeneratorStore,
		configurationStore: params.ConfigurationStore,
		stateEnginePicker:  params.StateEnginePicker,
		tenantMD:           params.TenantMD,
		cacheWorkflow:      params.CacheWorkflow,
	}
	return ws
}

// LoadWorkflowState loads an existing workflow execution state from storage.
// This is used to resume or inspect a workflow that was previously created and persisted.
//
// The method performs the following operations:
//  1. Loads the workflow state from storage using params.WorkflowStateStore
//  2. Extracts the workflow configuration ID from the loaded state
//  3. Loads the workflow configuration from storage using params.ConfigurationStore
//  4. Constructs and returns a WorkflowState instance with the loaded data
//
// Parameters:
//   - workflowId: The unique identifier of the workflow to load
//   - params: Dependencies required for loading (must include WorkflowStateStore and ConfigurationStore)
//
// Returns:
//   - A WorkflowState instance with the loaded execution state and configuration
//   - An error if the workflow is not found, configuration is missing, or loading fails
//
// Example usage:
//
//	params := WorkflowStateParams{
//	    WorkflowStateStore: workflowStateStore,
//	    ConfigurationStore: configStore,
//	    // ... other params
//	}
//	workflow, err := LoadWorkflowState("workflow-123", params)
//	if err != nil {
//	    return fmt.Errorf("failed to load workflow: %w", err)
//	}
// refreshFromStore replaces the in-memory workflow state with the persisted
// state. Safe only because every mutation is persisted before its lock is
// released, so under w.mu the in-memory copy holds no unpersisted changes;
// the store additionally merges per-step writes from other writers (the
// frontend activates fan-out steps directly). Caller must hold w.mu.
func (w *WorkflowState) refreshFromStore() error {
	if w.workflowStateStore == nil {
		return fmt.Errorf("workflow state store not configured")
	}
	ctx := context.Background()
	if w.tenantMD != nil {
		ctx = metadata.NewIncomingContext(ctx, w.tenantMD)
	}
	resp, err := w.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: w.workflowId()})
	if err != nil {
		return err
	}
	if resp.GetWorkflowState() == nil {
		return fmt.Errorf("workflow state %v not found", w.workflowId())
	}
	w.proto = resp.GetWorkflowState()
	return nil
}

func LoadWorkflowState(workflowId string, params WorkflowStateParams) (*WorkflowState, error) {
	ctx := context.Background()
	if params.TenantMD != nil {
		ctx = metadata.NewIncomingContext(ctx, params.TenantMD)
	}

	if workflowId == "" {
		return nil, fmt.Errorf("workflow id is required")
	}

	if params.WorkflowStateStore == nil {
		return nil, fmt.Errorf("workflow state store is required to load state")
	}

	if params.ConfigurationStore == nil {
		return nil, fmt.Errorf("configuration store is required to load state")
	}

	// Load workflow state from storage
	resp, err := params.WorkflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: workflowId})
	if err != nil {
		return nil, fmt.Errorf("failed to load workflow state %v: %w", workflowId, err)
	}

	workflowState := resp.GetWorkflowState()
	if workflowState == nil {
		return nil, fmt.Errorf("workflow state %v not found", workflowId)
	}

	// Load workflow configuration using the config id from the state
	workflowCfgId := workflowState.GetWorkflowCfgId()
	if workflowCfgId == "" {
		return nil, fmt.Errorf("workflow state %v has no workflow configuration id", workflowId)
	}

	workflowCfg, err := loadWorkflowConfig(ctx, params.ConfigurationStore, workflowCfgId)
	if err != nil {
		return nil, err
	}

	ws := &WorkflowState{
		proto:              workflowState,
		workflowCfg:        workflowCfg,
		log:                logger.S(),
		workflowStateStore: params.WorkflowStateStore,
		eventStore:         params.EventStore,
		eventProcessor:     params.EventProcessor,
		idGeneratorStore:   params.IdGeneratorStore,
		configurationStore: params.ConfigurationStore,
		stateEnginePicker:  params.StateEnginePicker,
		tenantMD:           params.TenantMD,
		cacheWorkflow:      params.CacheWorkflow,
	}

	// Watch any steps already in flight in the loaded snapshot: their
	// completions may never arrive (that can be why the workflow is being
	// loaded again in the first place).
	ws.mu.Lock()
	ws.armStepDeadlines()
	ws.mu.Unlock()

	return ws, nil
}

// HandleEventStateUpdate applies an event update, potentially starts a sub-workflow,
// fans out next steps, and marks the current step complete.
func (w *WorkflowState) HandleEventStateUpdate(eventState *model_pb.EventState) error {
	if w == nil || w.proto == nil || eventState == nil {
		return fmt.Errorf("invalid workflow state or event state")
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	// Arm liveness deadlines for whatever is in flight when this update has
	// been handled (deferred LIFO: runs before the unlock). This also picks
	// up steps another writer (the frontend fan-out) activated.
	defer w.armStepDeadlines()

	eventTime, stepState, done, err := w.validateEventState(eventState)
	if err != nil || done {
		return err
	}

	// A non-empty error means the step's execution failed permanently;
	// apply the step's failure policy instead of recording a completion.
	if eventState.GetError() != "" {
		return w.handleStepFailure(eventState, stepState, eventTime)
	}

	stepId := stepState.StepId
	eventId := eventState.GetEventId()

	// Track if workflow status changes (for mtime update)
	statusChanged := false

	// Transition workflow to IN_PROGRESS if this is the first event being processed
	if w.proto.Status == model_pb.WorkflowState_PENDING {
		w.proto.Status = model_pb.WorkflowState_IN_PROGRESS
		statusChanged = true
		w.log.Infof("workflow %v transitioned to IN_PROGRESS on step %v event %v",
			w.workflowId(), stepId, eventId)
	}

	if handled, err := w.maybeStartSubWorkflow(eventState, stepState, eventTime); handled || err != nil {
		return err
	}

	if err := w.validateSelectedNextStep(stepId, eventState.GetSelectedNextStepId()); err != nil {
		return err
	}

	// Mark the step as completed and set its event ID BEFORE activating next steps
	// so that downstream steps can retrieve this step's event payload
	stepState.Status = model_pb.StepState_COMPLETED
	stepState.EventId = eventId
	stepState.Mtime = eventTime
	stepState.SelectedNextStepId = eventState.GetSelectedNextStepId()

	w.log.Infof("workflow %v step %v completed with event %v", w.workflowId(), stepId, eventId)

	if err := w.activateNextSteps(stepId, eventTime, eventId, "after step completion"); err != nil {
		return err
	}

	// Check if workflow completed
	if w.checkAndUpdateCompletionStatus() {
		statusChanged = true
	}

	// Only update workflow mtime when status changes
	if statusChanged {
		w.proto.Mtime = eventTime
	}

	if err := w.PersistState(true); err != nil {
		return w.logError("workflow %v failed to persist state after step %v event %v: %v",
			w.workflowId(), stepId, eventId, err)
	}

	// Notify parent workflow if this sub-workflow just completed
	if err := w.notifyParentIfNeeded(); err != nil {
		return err
	}

	return nil
}

// Liveness watchdog: completions can be lost outright (event processor
// crash, dropped failure-report RPC), leaving a step EVENT_IN_PROGRESS
// forever with nothing ever reporting a failure. Each in-flight
// HTTP/integration step therefore gets a deadline — its execution bound plus
// grace — and when it fires with the step still in flight, the step's
// failure policy is applied as if the failure had been reported.
var (
	// stepDeadlineGrace is added on top of a processor's execution bound to
	// absorb queueing, dispatch latency, and clock slop.
	stepDeadlineGrace = 30 * time.Second
	// stepDeadlineDefault bounds steps whose processor sets no
	// max_execution_time_ms.
	stepDeadlineDefault = 10 * time.Minute
)

// stepDeadlineFor returns the watchdog duration for a step, or 0 when the
// step is exempt. Delayed, approval, and sub-workflow steps may legitimately
// stay in progress far longer than any execution bound, so only HTTP and
// integration processors are watched.
func (w *WorkflowState) stepDeadlineFor(stepId uint32) time.Duration {
	stepCfg, err := w.workflowCfg.StepById(stepId)
	if err != nil || stepCfg.Processor == nil {
		return 0
	}
	if !stepCfg.Processor.IsHTTP() && !stepCfg.Processor.IsIntegration() {
		return 0
	}
	deadline := stepDeadlineDefault
	if ms := stepCfg.Processor.MaxExecutionTimeMs(); ms > 0 {
		deadline = time.Duration(ms) * time.Millisecond
	}
	return deadline + stepDeadlineGrace
}

// armStepDeadlines schedules a liveness check for every in-flight step that
// doesn't already have one armed for its current event. Caller must hold w.mu.
func (w *WorkflowState) armStepDeadlines() {
	if w.proto == nil || w.workflowCfg == nil {
		return
	}
	for stepId, stepState := range w.proto.GetSteps() {
		if stepState.GetStatus() != model_pb.StepState_EVENT_IN_PROGRESS || stepState.GetEventId() == "" {
			continue
		}
		eventId := stepState.GetEventId()
		if w.armedDeadlines == nil {
			w.armedDeadlines = make(map[uint32]string)
		}
		if w.armedDeadlines[stepId] == eventId {
			continue
		}
		deadline := w.stepDeadlineFor(stepId)
		if deadline <= 0 {
			continue
		}
		w.armedDeadlines[stepId] = eventId
		delay := deadline - time.Since(time.UnixMilli(stepState.GetMtime()))
		if delay < time.Second {
			delay = time.Second
		}
		sid, eid := stepId, eventId
		time.AfterFunc(delay, func() { w.checkStepDeadline(sid, eid) })
	}
}

// checkStepDeadline fires when a step's watchdog deadline elapses. If the
// step is still in flight on the same event — including after a refresh from
// the store, in case another writer progressed it — its failure policy is
// applied with a deadline-exceeded error.
func (w *WorkflowState) checkStepDeadline(stepId uint32, eventId string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	stillInFlight := func() *model_pb.StepState {
		st := w.proto.GetSteps()[stepId]
		if st != nil && st.GetStatus() == model_pb.StepState_EVENT_IN_PROGRESS && st.GetEventId() == eventId {
			return st
		}
		return nil
	}

	stepState := stillInFlight()
	if stepState != nil {
		if err := w.refreshFromStore(); err != nil {
			w.log.Warnf("workflow %v deadline check for step %v could not refresh state: %v",
				w.workflowId(), stepId, err)
		}
		stepState = stillInFlight()
	}
	if w.armedDeadlines[stepId] == eventId {
		delete(w.armedDeadlines, stepId)
	}
	if stepState == nil {
		// Step progressed; the refresh may have revealed other in-flight steps.
		w.armStepDeadlines()
		return
	}

	deadline := w.stepDeadlineFor(stepId)
	now := time.Now().UnixMilli()
	w.log.Errorf("workflow %v step %v exceeded its deadline (%s) with no completion or failure report; applying failure policy",
		w.workflowId(), stepId, deadline)
	if err := w.handleStepFailure(&model_pb.EventState{
		EventId:    eventId,
		WorkflowId: w.workflowId(),
		StepId:     stepId,
		Mtime:      now,
		Error:      fmt.Sprintf("step deadline exceeded: no completion within %s", deadline),
	}, stepState, now); err != nil {
		w.log.Errorf("workflow %v failed to apply deadline failure for step %v: %v", w.workflowId(), stepId, err)
	}
	w.armStepDeadlines()
}

// handleStepFailure applies the step's failure policy after the event
// processor reports a permanent execution failure. Caller must hold w.mu.
func (w *WorkflowState) handleStepFailure(eventState *model_pb.EventState, stepState *model_pb.StepState, eventTime int64) error {
	stepId := stepState.StepId
	errMsg := eventState.GetError()

	stepCfg, err := w.workflowCfg.StepById(stepId)
	if err != nil {
		return w.logError("workflow %v failed to get step %v config for failure handling: %v",
			w.workflowId(), stepId, err)
	}

	switch stepCfg.FailureAction() {
	case model_pb.FailurePolicy_FAILURE_ACTION_SKIP:
		stepState.Status = model_pb.StepState_SKIPPED
		// Clear the dispatched input event id: a skipped step has no output,
		// and a stale id would be treated as an input payload by downstream
		// steps and fail event lookup.
		stepState.EventId = ""
		stepState.Mtime = eventTime
		w.log.Warnf("workflow %v step %v failed (%s); policy SKIP — continuing without its output",
			w.workflowId(), stepId, errMsg)
		if err := w.activateNextSteps(stepId, eventTime, "", "state after step skip"); err != nil {
			return err
		}

	case model_pb.FailurePolicy_FAILURE_ACTION_DEFAULT_OUTPUT:
		outputEventId, err := w.synthesizeDefaultOutputEvent(stepCfg, eventTime)
		if err != nil {
			return w.logError("workflow %v step %v failed (%s) and default-output synthesis also failed: %v",
				w.workflowId(), stepId, errMsg, err)
		}
		stepState.Status = model_pb.StepState_COMPLETED
		stepState.EventId = outputEventId
		stepState.Mtime = eventTime
		w.log.Warnf("workflow %v step %v failed (%s); policy DEFAULT_OUTPUT — completed with synthesized event %v",
			w.workflowId(), stepId, errMsg, outputEventId)
		if err := w.activateNextSteps(stepId, eventTime, outputEventId, "state after default-output completion"); err != nil {
			return err
		}

	default: // FAILURE_ACTION_FAIL
		stepState.Status = model_pb.StepState_FAILED
		stepState.Mtime = eventTime
		w.proto.Status = model_pb.WorkflowState_FAILED
		w.proto.Mtime = eventTime
		w.log.Errorf("workflow %v FAILED: step %v failed permanently: %s", w.workflowId(), stepId, errMsg)
	}

	if w.checkAndUpdateCompletionStatus() {
		w.proto.Mtime = eventTime
	}

	if err := w.PersistState(true); err != nil {
		return w.logError("workflow %v failed to persist state after step %v failure handling: %v",
			w.workflowId(), stepId, err)
	}

	return w.notifyParentIfNeeded()
}

// synthesizeDefaultOutputEvent stores an event whose "result" is the step's
// configured default_output, so downstream input mappings resolve as if the
// step had completed normally.
func (w *WorkflowState) synthesizeDefaultOutputEvent(stepCfg *configs.Step, eventTime int64) (string, error) {
	if w.idGeneratorStore == nil || w.eventStore == nil {
		return "", fmt.Errorf("id generator and event store are required to synthesize a default output")
	}
	defaultOutput := stepCfg.OnFailure().GetDefaultOutput()
	if defaultOutput == nil {
		defaultOutput = &structpb.Struct{}
	}

	ctx := w.tenantCtx()
	idResp, err := w.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		return "", fmt.Errorf("failed to generate event id: %w", err)
	}

	event := &model_pb.Event{
		EventId: idResp.GetId(),
		Ctime:   uint64(eventTime),
		Event: &structpb.Struct{Fields: map[string]*structpb.Value{
			"result": structpb.NewStructValue(defaultOutput),
		}},
		Workflow: &model_pb.Event_WorkflowCfgId{WorkflowCfgId: w.proto.GetWorkflowCfgId()},
	}
	if _, err := w.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: event}); err != nil {
		return "", fmt.Errorf("failed to store synthesized default output event: %w", err)
	}
	return idResp.GetId(), nil
}

// validateEventState checks workflow/step alignment and readiness. It returns
// the event timestamp, the mutable step state, a done flag if the step was
// already completed, and any validation error.
func (w *WorkflowState) validateEventState(eventState *model_pb.EventState) (int64, *model_pb.StepState, bool, error) {
	eventWorkflowId := eventState.GetWorkflowId()
	eventId := eventState.GetEventId()
	stepId := eventState.GetStepId()

	if eventWorkflowId == "" {
		return 0, nil, false, w.logError("workflow %v received event %v without workflow_id", w.workflowId(), eventId)
	}

	if w.workflowId() != eventWorkflowId {
		return 0, nil, false, w.logError("workflow %v received event %v for different workflow %v",
			w.workflowId(), eventId, eventWorkflowId)
	}

	eventTime := eventState.GetMtime()
	if eventTime == 0 {
		eventTime = time.Now().UnixMilli()
	}

	stepState, err := w.getOrCreateStepState(stepId)
	if err != nil {
		return 0, nil, false, w.logError("workflow %v failed to get step %v state: %v", w.workflowId(), stepId, err)
	}

	if stepState.Status == model_pb.StepState_COMPLETED {
		w.log.Debugf("workflow %v step %v already completed, ignoring event %v", w.workflowId(), stepId, eventId)
		return eventTime, stepState, true, nil
	}

	if stepState.Status != model_pb.StepState_EVENT_IN_PROGRESS && stepState.Status != model_pb.StepState_WORKFLOW_IN_PROGRESS {
		// The frontend activates fan-out steps and persists them directly to
		// the store, so this cached snapshot can predate that write when a
		// fast sibling completes first. Refresh once before rejecting.
		if err := w.refreshFromStore(); err != nil {
			w.log.Warnf("workflow %v failed to refresh state before rejecting event %v: %v", w.workflowId(), eventId, err)
		} else if refreshed, rErr := w.getOrCreateStepState(stepId); rErr == nil {
			stepState = refreshed
			if stepState.Status == model_pb.StepState_COMPLETED {
				w.log.Debugf("workflow %v step %v already completed after refresh, ignoring event %v", w.workflowId(), stepId, eventId)
				return eventTime, stepState, true, nil
			}
		}
	}

	if stepState.Status != model_pb.StepState_EVENT_IN_PROGRESS && stepState.Status != model_pb.StepState_WORKFLOW_IN_PROGRESS {
		return 0, nil, false, w.logError("workflow %v step %v not in progress (status=%v), ignoring event %v",
			w.workflowId(), stepId, stepState.Status, eventId)
	}

	return eventTime, stepState, false, nil
}

// maybeStartSubWorkflow kicks off a child workflow when the event carries a
// workflow payload or when the step has a static sub-workflow configuration.
// Lambda-provided workflow configuration takes precedence over static step configuration.
// Returns true when a sub-workflow was launched and the caller should stop processing the parent step.
func (w *WorkflowState) maybeStartSubWorkflow(eventState *model_pb.EventState, stepState *model_pb.StepState, eventTime int64) (bool, error) {
	if stepState.Status != model_pb.StepState_EVENT_IN_PROGRESS {
		return false, nil
	}

	stepId := stepState.StepId
	eventId := eventState.GetEventId()

	// Determine the workflow_cfg_id to use for sub-workflow:
	// 1. Lambda-provided workflow_cfg_id takes priority (from eventState)
	// 2. Check if step has inline workflow_cfg - register it and use its ID
	// 3. Fall back to workflow_cfg_id reference from static step configuration
	workflowCfgId := eventState.GetWorkflowCfgId()
	source := "lambda"
	if workflowCfgId == "" {
		// Check if step has static sub-workflow configuration
		stepCfg, err := w.workflowCfg.StepById(stepId)
		if err == nil && stepCfg != nil {
			// First check for inline workflow_cfg
			if inlineCfg := stepCfg.Proto().GetWorkflowCfg(); inlineCfg != nil {
				ctx := w.tenantCtx()

				// Generate ID if not provided
				if inlineCfg.GetId() == "" {
					idResp, err := w.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
					if err != nil {
						return false, w.logError("workflow %v failed to generate ID for inline sub-workflow config at step %v: %v",
							w.workflowId(), stepId, err)
					}
					inlineCfg.Id = idResp.GetId()
					w.log.Infof("workflow %v step %v: generated ID %v for inline sub-workflow", w.workflowId(), stepId, inlineCfg.Id)
				}

				// A sub-workflow inherits its parent's owning team. This runs
				// with no user identity, so the configuration store cannot
				// derive a team from membership; without this the sub-workflow
				// would be stamped with the default team and lose access to
				// every processor its parent was authored against.
				if inlineCfg.GetTeam() == "" {
					inlineCfg.Team = configs.WorkflowTeam(w.workflowCfg.Proto())
				}

				// Register the inline workflow configuration
				_, err := w.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
					WorkflowCfg: inlineCfg,
				})
				if err != nil {
					return false, w.logError("workflow %v failed to register inline sub-workflow config for step %v: %v",
						w.workflowId(), stepId, err)
				}
				workflowCfgId = inlineCfg.GetId()
				source = "inline config"
			} else {
				// Fall back to workflow_cfg_id reference
				workflowCfgId = stepCfg.Proto().GetWorkflowCfgId()
				source = "static config"
			}
		}
	}

	if workflowCfgId == "" {
		w.log.Debugf("workflow %v step %v: no sub-workflow configured", w.workflowId(), stepId)
		return false, nil
	}

	w.log.Infof("workflow %v step %v: starting sub-workflow with config %v (source: %v)",
		w.workflowId(), stepId, workflowCfgId, source)

	subWorkflowId, err := w.getOrCreateWorkflow(workflowCfgId, eventState)
	if err != nil {
		return false, w.logError("workflow %v failed to create sub-workflow for step %v: %v",
			w.workflowId(), stepId, err)
	}

	if subWorkflowId == "" {
		return false, nil
	}

	stepState.WorkflowId = subWorkflowId
	stepState.Status = model_pb.StepState_WORKFLOW_IN_PROGRESS
	stepState.EventId = eventId
	stepState.Mtime = eventTime

	// Note: workflow mtime only updated on workflow status changes, not step changes

	if err := w.PersistState(false); err != nil {
		return false, w.logError("workflow %v failed to persist state after triggering sub-workflow %v for step %v: %v",
			w.workflowId(), subWorkflowId, stepId, err)
	}

	w.log.Infof("workflow %v step %v transitioned to WORKFLOW_IN_PROGRESS (sub-workflow: %v, event: %v)",
		w.workflowId(), stepId, subWorkflowId, eventId)

	return true, nil
}

// areAllInputsCompleted checks if all input steps for a given step are COMPLETED.
// This is used to implement the fan-in pattern where a step with multiple inputs
// should only be activated when ALL its inputs have completed.
func (w *WorkflowState) areAllInputsCompleted(stepID uint32) (bool, error) {
	stepCfg, err := w.workflowCfg.StepById(stepID)
	if err != nil {
		return false, fmt.Errorf("failed to get step configuration for step %v: %w", stepID, err)
	}

	// Quorum fan-in: activate once min_ready_inputs inputs are finished
	// instead of waiting for all of them. Branch-gated dependencies are
	// rejected at validation time for quorum steps.
	if minReady := stepCfg.MinReadyInputs(); minReady > 0 {
		ready := uint32(0)
		for _, inputStepID := range stepCfg.Inputs() {
			inputStepState, exists := w.proto.Steps[inputStepID]
			if !exists {
				continue
			}
			if inputStepState.Status == model_pb.StepState_COMPLETED ||
				inputStepState.Status == model_pb.StepState_SKIPPED {
				ready++
			}
		}
		return ready >= minReady, nil
	}

	for _, inputStepID := range stepCfg.Inputs() {
		inputStepState, exists := w.proto.Steps[inputStepID]
		if !exists {
			// Input step state doesn't exist yet - not completed
			return false, nil
		}
		if inputStepState.Status != model_pb.StepState_COMPLETED &&
			inputStepState.Status != model_pb.StepState_SKIPPED {
			// Input step exists but not finished (SKIPPED counts as
			// satisfied: the step's failure policy chose to continue
			// without its output)
			return false, nil
		}
		dependency := stepCfg.DependencyFrom(inputStepID)
		if dependency != nil && len(dependency.GetBranches()) > 0 && inputStepState.GetSelectedNextStepId() != stepID {
			// The input completed, but selected a mutually exclusive target.
			return false, nil
		}
	}

	return true, nil
}

// activateNextSteps enqueues events for downstream steps and persists
// intermediate state once if any events were created.
// If the workflow is paused, no new steps are activated (returns nil without error).
//
// For steps with multiple inputs (fan-in pattern), the step is only activated
// when ALL input steps are COMPLETED. This ensures that convergence steps
// wait for all parallel branches to complete before executing.
func (w *WorkflowState) activateNextSteps(stepID uint32, eventTime int64, eventID, persistContext string) error {
	// Don't activate new steps if workflow is paused
	if w.isPaused() {
		w.log.Debugf("workflow %v is paused, skipping activation of downstream steps for step %v",
			w.workflowId(), stepID)
		return nil
	}

	nextSteps, err := w.workflowCfg.StepsByInput(stepID)
	if err != nil {
		if errors.Is(err, configs.ErrNotFound) {
			return nil
		}
		return w.logError("workflow %v failed to resolve downstream steps for step %v: %v",
			w.workflowId(), stepID, err)
	}

	if w.workflowCfg.HasBranchesFrom(stepID) {
		selectedID := uint32(0)
		if state := w.proto.Steps[stepID]; state != nil {
			selectedID = state.GetSelectedNextStepId()
		}
		if selectedID == 0 {
			w.log.Infof("workflow %v branching step %v selected no downstream target", w.workflowId(), stepID)
			return nil
		}
		nextSteps = []uint32{selectedID}
	}

	if len(nextSteps) > 0 {
		w.log.Debugf("workflow %v step %v: activating %d downstream steps: %v",
			w.workflowId(), stepID, len(nextSteps), nextSteps)
	}

	// Phase 1: Prepare events for all eligible steps (updates in-memory state only)
	var preparedEvents []preparedEvent

	for _, nextStepID := range nextSteps {
		nextStepState, err := w.getOrCreateStepState(nextStepID)
		if err != nil {
			return w.logError("workflow %v failed to get/create step state for step %v: %v",
				w.workflowId(), nextStepID, err)
		}

		if nextStepState.Status == model_pb.StepState_COMPLETED {
			w.log.Debugf("workflow %v step %v: already COMPLETED, skipping", w.workflowId(), nextStepID)
			continue
		}

		if nextStepState.Status == model_pb.StepState_EVENT_IN_PROGRESS {
			w.log.Debugf("workflow %v step %v: already EVENT_IN_PROGRESS, skipping", w.workflowId(), nextStepID)
			continue
		}

		if nextStepState.Status == model_pb.StepState_WORKFLOW_IN_PROGRESS {
			w.log.Debugf("workflow %v step %v: already WORKFLOW_IN_PROGRESS, skipping", w.workflowId(), nextStepID)
			continue
		}

		// Check if all inputs are completed (fan-in support)
		// A step should only be activated when ALL its inputs are ready
		allInputsReady, err := w.areAllInputsCompleted(nextStepID)
		if err != nil {
			return w.logError("workflow %v failed to check inputs for step %v: %v",
				w.workflowId(), nextStepID, err)
		}
		if !allInputsReady {
			w.log.Debugf("workflow %v step %v: not all inputs completed yet, waiting for other inputs",
				w.workflowId(), nextStepID)
			continue
		}

		prepared, err := w.prepareEventForStep(nextStepState, eventTime)
		if err != nil {
			return w.logError("workflow %v failed to prepare event for step %v: %v",
				w.workflowId(), nextStepID, err)
		}

		preparedEvents = append(preparedEvents, prepared)
	}

	if len(preparedEvents) == 0 {
		return nil
	}

	// Phase 2: Persist state so all step transitions are visible in the store
	// BEFORE any async event processing starts
	if err := w.PersistState(false); err != nil {
		return w.logError("workflow %v failed to persist %v: %v",
			w.workflowId(), persistContext, err)
	}

	// Phase 3: Dispatch events for processing (may spawn async goroutines)
	for _, pe := range preparedEvents {
		if err := w.dispatchPreparedEvent(pe); err != nil {
			return w.logError("workflow %v failed to dispatch event for step %v: %v",
				w.workflowId(), pe.stepState.StepId, err)
		}
	}

	return nil
}

func (w *WorkflowState) validateSelectedNextStep(stepID, selectedID uint32) error {
	routes := w.workflowCfg.BranchTargetsByInput(stepID)
	if len(routes) == 0 {
		if selectedID != 0 {
			return w.logError("workflow %v step %v selected downstream step %v but has no branches configured", w.workflowId(), stepID, selectedID)
		}
		return nil
	}
	if selectedID == 0 {
		return w.logError("workflow %v branching step %v completed without selecting a downstream step", w.workflowId(), stepID)
	}
	for _, route := range routes {
		if route.TargetStepID == selectedID {
			return nil
		}
	}
	return w.logError("workflow %v step %v selected downstream step %v outside its configured branches", w.workflowId(), stepID, selectedID)
}

// preparedEvent holds the data needed to dispatch an event after state has been persisted.
type preparedEvent struct {
	stepState    *model_pb.StepState
	event        *model_pb.Event
	eventState   *model_pb.EventState
	hasProcessor bool
}

// prepareEventForStep creates the event and event state, updates the step state to
// EVENT_IN_PROGRESS in memory, but does NOT dispatch the event for processing.
// The caller must persist state and then call dispatchPreparedEvent.
func (w *WorkflowState) prepareEventForStep(stepState *model_pb.StepState, eventTime int64) (preparedEvent, error) {
	ctx := w.tenantCtx()

	if w.idGeneratorStore == nil {
		return preparedEvent{}, fmt.Errorf("idGeneratorStore is required to create events")
	}

	// Get step configuration to check if it has a processor
	stepCfg, err := w.workflowCfg.StepById(stepState.StepId)
	if err != nil {
		return preparedEvent{}, fmt.Errorf("failed to get step configuration for step %v: %w", stepState.StepId, err)
	}

	// Use helper to construct event payload with inputs
	combinedPayload, err := GetStepEventPayload(w.workflowCfg, w.proto, stepState.StepId)
	if err != nil {
		return preparedEvent{}, fmt.Errorf("failed to construct event payload for step %v: %w", stepState.StepId, err)
	}

	payloadStruct, err := structpb.NewStruct(combinedPayload)
	if err != nil {
		return preparedEvent{}, fmt.Errorf("failed to create event payload struct: %w", err)
	}

	// Generate event ID using proto service interface
	idResp, err := w.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		return preparedEvent{}, fmt.Errorf("failed to generate event id: %w", err)
	}
	eventId := idResp.GetId()

	// Create Event
	event := &model_pb.Event{
		EventId: eventId,
		Event:   payloadStruct,
		Ctime:   uint64(time.Now().UnixMilli()),
	}

	// Create an EventState
	eventState := &model_pb.EventState{
		EventId:    eventId,
		WorkflowId: w.workflowId(),
		StepId:     stepState.StepId,
		Mtime:      eventTime,
	}

	// Update step state to EVENT_IN_PROGRESS before processing
	stepState.Status = model_pb.StepState_EVENT_IN_PROGRESS
	stepState.EventId = eventId
	stepState.Mtime = eventTime

	w.log.Infof("workflow %v step %v: created event %v, transitioning to EVENT_IN_PROGRESS",
		w.workflowId(), stepState.StepId, eventId)

	return preparedEvent{
		stepState:    stepState,
		event:        event,
		eventState:   eventState,
		hasProcessor: stepCfg.HasProcessor(),
	}, nil
}

// dispatchPreparedEvent sends a prepared event for processing. For steps with a processor,
// the event is sent to the event processor which invokes the lambda. For processor-less
// steps with a sub_workflow, the step's input is used directly as the trigger event.
// State must be persisted before calling this method.
func (w *WorkflowState) dispatchPreparedEvent(pe preparedEvent) error {
	ctx := w.tenantCtx()

	if pe.hasProcessor {
		// Step has a processor - use event processor to invoke lambda
		if w.eventProcessor == nil {
			return fmt.Errorf("eventProcessor is required for steps with processors")
		}

		// Enqueue event using proto service interface
		_, err := w.eventProcessor.ProcessEvent(ctx, &services_pb.ProcessEventRequest{
			Event:      pe.event,
			EventState: pe.eventState,
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue event for step %v: %w", pe.stepState.StepId, err)
		}
	} else {
		// Step has no processor - it must have a sub_workflow
		// Use the step's input as the trigger event for the sub-workflow directly
		w.log.Infof("workflow %v step %v: processor-less step, directly triggering sub-workflow",
			w.workflowId(), pe.stepState.StepId)

		// Store the event so it can be retrieved by the sub-workflow
		if w.eventStore != nil {
			_, err := w.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: pe.event})
			if err != nil {
				return fmt.Errorf("failed to store event for step %v: %w", pe.stepState.StepId, err)
			}
		}

		// Directly handle the event state update - this will trigger the sub-workflow
		// via maybeStartSubWorkflow since the step has a sub_workflow defined
		go func() {
			if err := w.HandleEventStateUpdate(pe.eventState); err != nil {
				w.log.Errorf("workflow %v step %v: failed to handle event state update for processor-less step: %v",
					w.workflowId(), pe.stepState.StepId, err)
			}
		}()
	}

	return nil
}

// PersistState saves the current workflow state to storage.
func (w *WorkflowState) PersistState(intermediate bool) error {
	ctx := w.tenantCtx()
	if w.workflowStateStore != nil {
		_, err := w.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
			WorkflowState: w.proto,
			Intermediate:  intermediate,
		})
		return err
	}
	return nil
}

// getOrCreateStepState returns a step state or lazily initializes it as pending.
func (w *WorkflowState) getOrCreateStepState(stepID uint32) (*model_pb.StepState, error) {
	stepState, exists := w.proto.Steps[stepID]
	if exists {
		return stepState, nil
	}

	stepState = &model_pb.StepState{
		StepId: stepID,
		Status: model_pb.StepState_PENDING_INPUTS,
		Mtime:  time.Now().UnixMilli(),
	}

	w.proto.Steps[stepID] = stepState
	return stepState, nil
}

// getOrCreateWorkflow builds a new workflow state from the given workflow configuration ID.
// The workflowCfgId parameter specifies the configuration to use for the sub-workflow.
// The eventState provides context like event ID and timestamp for the sub-workflow.
func (w *WorkflowState) getOrCreateWorkflow(workflowCfgId string, eventState *model_pb.EventState) (string, error) {
	ctx := w.tenantCtx()

	if eventState == nil {
		return "", fmt.Errorf("eventState is required")
	}

	if workflowCfgId == "" {
		return "", nil
	}

	workflowCfg, err := loadWorkflowConfig(ctx, w.configurationStore, workflowCfgId)
	if err != nil {
		return "", err
	}

	// Create new workflow state using parent's dependencies
	newWorkflowState := NewWorkflowState(workflowCfg, w.params())

	// Set parent workflow ID to establish the relationship
	newWorkflowState.proto.ParentWorkflowId = w.workflowId()

	// Inherit user/org identity from parent workflow
	newWorkflowState.proto.UserId = w.proto.GetUserId()
	newWorkflowState.proto.OrgId = w.proto.GetOrgId()

	w.log.Infof("workflow %v: created sub-workflow %v with config %v",
		w.workflowId(), newWorkflowState.workflowId(), workflowCfgId)

	// Register the sub-workflow in the service cache so concurrent
	// HandleEventStateUpdate calls operate on the same instance
	if w.cacheWorkflow != nil {
		w.cacheWorkflow(newWorkflowState.workflowId(), newWorkflowState)
	}

	// Persist the new workflow state
	if err := newWorkflowState.PersistState(false); err != nil {
		return "", fmt.Errorf("failed to persist new workflow state: %w", err)
	}

	eventTime := eventState.GetMtime()
	if eventTime == 0 {
		eventTime = time.Now().UnixMilli()
	}

	entryStepState, err := newWorkflowState.getOrCreateStepState(EntryStepId)
	if err != nil {
		return "", fmt.Errorf("failed to initialize entry step for sub-workflow %v: %w",
			newWorkflowState.workflowId(), err)
	}

	// The sub-workflow's entry event *is* the parent step's output event —
	// they share an id deliberately, and the parent's payload is the data the
	// sub-workflow was started with.
	//
	// Storing a synthetic payload here unconditionally overwrote that, because
	// StoreEvent is keyed by event id and every backend upserts. The result
	// was that no sub-workflow could ever receive anything from its parent:
	// its entry resolved to {workflow_id, step_id, parent_event_id}, and the
	// only field naming the lost data, parent_event_id, is read nowhere in the
	// tree. So the write both destroyed the payload and was never consumed.
	//
	// An entry event is therefore only synthesized when none exists — the case
	// where the parent step produced no output event of its own.
	entryEventId := eventState.GetEventId()
	if existing, getErr := newWorkflowState.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{
		EventId: entryEventId,
	}); getErr == nil && existing.GetEvent() != nil {
		w.log.Infof("workflow %v: sub-workflow %v inherits entry event %v from its parent step",
			w.workflowId(), newWorkflowState.workflowId(), entryEventId)
	} else {
		entryEventPayload, payloadErr := structpb.NewStruct(map[string]interface{}{
			"workflow_id":     newWorkflowState.workflowId(),
			"step_id":         EntryStepId,
			"parent_event_id": entryEventId,
		})
		if payloadErr != nil {
			return "", fmt.Errorf("failed to create entry event payload struct: %w", payloadErr)
		}

		entryEvent := &model_pb.Event{
			EventId: entryEventId,
			Event:   entryEventPayload,
			Ctime:   uint64(eventTime),
		}

		if _, storeErr := newWorkflowState.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: entryEvent}); storeErr != nil {
			w.log.Warnf("failed to store entry event %v: %v", entryEventId, storeErr)
		}
	}

	entryStepState.Status = model_pb.StepState_EVENT_IN_PROGRESS
	entryStepState.EventId = entryEventId
	entryStepState.Mtime = eventTime

	entryEventState := &model_pb.EventState{
		EventId:    eventState.GetEventId(),
		WorkflowId: newWorkflowState.workflowId(),
		StepId:     EntryStepId,
		Mtime:      eventTime,
	}

	if err := newWorkflowState.HandleEventStateUpdate(entryEventState); err != nil {
		return "", fmt.Errorf("failed to trigger sub-workflow %v entry step: %w",
			newWorkflowState.workflowId(), err)
	}

	return newWorkflowState.workflowId(), nil
}

// HandleSubWorkflowStateUpdate marks the parent step as complete once a child workflow finishes.
func (w *WorkflowState) HandleSubWorkflowStateUpdate(subWorkflowState *model_pb.WorkflowState) error {
	ctx := w.tenantCtx()

	if w == nil || w.proto == nil {
		return fmt.Errorf("invalid workflow state")
	}

	if subWorkflowState == nil {
		return fmt.Errorf("sub-workflow state is required")
	}

	subWorkflowId := subWorkflowState.GetWorkflowId()
	if subWorkflowId == "" {
		return fmt.Errorf("sub-workflow id is required")
	}

	w.log.Debugf("workflow %v: processing sub-workflow %v state update (status: %v)",
		w.workflowId(), subWorkflowId, subWorkflowState.GetStatus())

	// Lock for concurrency control
	w.mu.Lock()
	defer w.mu.Unlock()

	// Verify this sub-workflow belongs to this parent workflow
	if subWorkflowState.GetParentWorkflowId() != w.workflowId() {
		return w.logError("sub-workflow %v does not belong to parent workflow %v (claims parent: %v)",
			subWorkflowId, w.workflowId(), subWorkflowState.GetParentWorkflowId())
	}

	// Load sub-workflow configuration to get result step IDs
	subWorkflowCfgId := subWorkflowState.GetWorkflowCfgId()
	if subWorkflowCfgId == "" {
		return w.logError("sub-workflow %v has no configuration id", subWorkflowId)
	}

	subWorkflowCfg, err := loadWorkflowConfig(ctx, w.configurationStore, subWorkflowCfgId)
	if err != nil {
		return w.logError("workflow %v: failed to load sub-workflow %v config: %v",
			w.workflowId(), subWorkflowId, err)
	}

	// Is the sub-workflow actually finished?
	//
	// This used to require every result step to be COMPLETED. A branching
	// workflow completes exactly one arm — the others are never created — so
	// a parent waiting on all six of publish's result steps waited on five
	// that would never exist, and the parent step stayed WORKFLOW_IN_PROGRESS
	// forever. The sub-workflow had already declared itself COMPLETED via
	// IsWorkflowCompleted, which resolves branches and accepts SKIPPED, so the
	// two checks disagreed about the same run.
	//
	// There is only one definition of "completed", and it is that one.
	if !IsWorkflowCompleted(subWorkflowCfg, subWorkflowState) {
		w.log.Debugf("workflow %v: sub-workflow %v not yet completed, waiting",
			w.workflowId(), subWorkflowId)
		return nil // Not an error, just not ready yet
	}

	// All result steps completed - find the parent step that triggered this sub-workflow
	var parentStepId uint32
	var parentStepState *model_pb.StepState
	for stepId, stepState := range w.proto.Steps {
		if stepState.WorkflowId == subWorkflowId && stepState.Status == model_pb.StepState_WORKFLOW_IN_PROGRESS {
			parentStepId = stepId
			parentStepState = stepState
			break
		}
	}

	if parentStepState == nil {
		return w.logError("parent step for sub-workflow %v not found in workflow %v",
			subWorkflowId, w.workflowId())
	}

	w.log.Infof("workflow %v step %v: sub-workflow %v completed, processing results",
		w.workflowId(), parentStepId, subWorkflowId)

	eventTime := time.Now().UnixMilli()

	// Use helper function to get sub-workflow outputs
	subWorkflowPayload, err := GetWorkflowEventPayload(subWorkflowCfg, subWorkflowState)
	if err != nil {
		return w.logError("workflow %v: failed to construct sub-workflow %v event payload: %v",
			w.workflowId(), subWorkflowId, err)
	}

	// Extract outputs from the sub-workflow payload
	outputs, ok := subWorkflowPayload["outputs"]
	if !ok {
		return w.logError("workflow %v: sub-workflow %v payload missing outputs field",
			w.workflowId(), subWorkflowId)
	}

	// Create combined event payload representing sub-workflow completion
	subWorkflowEventPayloadStruct, err := structpb.NewStruct(map[string]interface{}{
		"workflow_id":     w.workflowId(),
		"step_id":         parentStepId,
		"sub_workflow_id": subWorkflowId,
		"outputs":         outputs,
	})
	if err != nil {
		return w.logError("workflow %v: failed to create sub-workflow completion event struct: %v",
			w.workflowId(), err)
	}

	// Generate new event ID for the sub-workflow completion
	idResp, err := w.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		return w.logError("workflow %v: failed to generate sub-workflow event id: %v",
			w.workflowId(), err)
	}
	subWorkflowEventId := idResp.GetId()

	// Create and store the sub-workflow completion event
	subWorkflowEvent := &model_pb.Event{
		EventId: subWorkflowEventId,
		Event:   subWorkflowEventPayloadStruct,
		Ctime:   uint64(eventTime),
	}

	if _, err := w.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: subWorkflowEvent}); err != nil {
		return w.logError("workflow %v: failed to store sub-workflow completion event: %v",
			w.workflowId(), err)
	}

	// Mark parent step as completed
	parentStepState.Status = model_pb.StepState_COMPLETED
	parentStepState.EventId = subWorkflowEventId
	parentStepState.Mtime = eventTime

	w.log.Infof("workflow %v step %v transitioned to COMPLETED (sub-workflow: %v, event: %v)",
		w.workflowId(), parentStepId, subWorkflowId, subWorkflowEventId)

	// Trigger next steps in parent workflow
	if err := w.activateNextSteps(parentStepId, eventTime, subWorkflowEventId,
		fmt.Sprintf("state after sub-workflow %v completion", subWorkflowId)); err != nil {
		return err
	}

	// Check if workflow is now completed - only update mtime on status change
	if w.checkAndUpdateCompletionStatus() {
		w.proto.Mtime = eventTime
	}

	// Persist final state
	if err := w.PersistState(true); err != nil {
		return w.logError("workflow %v failed to persist state after sub-workflow %v completion: %v",
			w.workflowId(), subWorkflowId, err)
	}

	// Notify parent workflow if this workflow (which itself is handling a sub-workflow completion)
	// just completed (handles nested sub-workflows case)
	if err := w.notifyParentIfNeeded(); err != nil {
		return err
	}

	return nil
}

// Proto exposes the underlying protobuf WorkflowState.
func (w *WorkflowState) Proto() *model_pb.WorkflowState {
	return w.proto
}
