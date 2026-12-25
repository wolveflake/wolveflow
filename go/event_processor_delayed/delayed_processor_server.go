// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_delayed

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/btree"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// scheduledEvent represents an event scheduled for delayed processing
type scheduledEvent struct {
	executionTime time.Time
	eventId       string
	event         *model_pb.Event
	eventState    *model_pb.EventState
	durationMs    uint64
	scheduledAt   time.Time
	tenantMD      metadata.MD // tenant metadata from the original request
	carried       *structpb.Struct
}

// Less implements btree.LessFunc for scheduledEvent ordering by execution time
func (a *scheduledEvent) Less(b *scheduledEvent) bool {
	if a.executionTime.Equal(b.executionTime) {
		return a.eventId < b.eventId
	}
	return a.executionTime.Before(b.executionTime)
}

// delayedProcessorServer implements the EventProcessor gRPC server for delayed events
type delayedProcessorServer struct {
	services_pb.UnimplementedEventProcessorServer
	service *DelayedEventProcessorService
	log     *zap.SugaredLogger

	// btree for scheduling events by execution time
	tree *btree.BTreeG[*scheduledEvent]
	mu   sync.Mutex

	// eventIndex maps event IDs to scheduled events for cancellation
	eventIndex map[string]*scheduledEvent

	// timer fires when the earliest event should be processed
	timer *time.Timer
}

// newDelayedProcessorServer creates a new delayedProcessorServer instance
func newDelayedProcessorServer(service *DelayedEventProcessorService) *delayedProcessorServer {
	return &delayedProcessorServer{
		service:    service,
		log:        logger.S(),
		tree:       btree.NewG[*scheduledEvent](32, func(a, b *scheduledEvent) bool { return a.Less(b) }),
		eventIndex: make(map[string]*scheduledEvent),
	}
}

// ProcessEvent implements the EventProcessor.ProcessEvent RPC method.
// For delayed processors, this schedules the event for future execution.
func (s *delayedProcessorServer) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	s.log.Infof("Received delayed ProcessEvent request")

	event := req.GetEvent()
	eventState := req.GetEventState()

	// Step 1: Validate the event and event state
	if err := s.validateRequest(event, eventState); err != nil {
		s.log.Errorf("Validation failed: %v", err)
		return nil, status.Errorf(codes.InvalidArgument, "validation failed: %v", err)
	}

	s.log.Infof("Processing delayed event ID: %s for workflow: %s, step: %d",
		event.GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId())

	// Step 2: Find workflow configuration to get the delay duration
	workflowCfg, err := s.getWorkflowConfiguration(ctx, eventState)
	if err != nil {
		s.log.Errorf("Failed to get workflow configuration: %v", err)
		return nil, status.Errorf(codes.NotFound, "failed to get workflow configuration: %v", err)
	}

	// Step 3: Get the step configuration and verify it's a delayed processor
	step, err := workflowCfg.StepById(eventState.GetStepId())
	if err != nil {
		s.log.Errorf("Step not found: %v", err)
		return nil, status.Errorf(codes.NotFound, "step %d not found in workflow: %v", eventState.GetStepId(), err)
	}

	processor := step.Processor
	if processor == nil {
		s.log.Errorf("No processor configured for step %d", eventState.GetStepId())
		return nil, status.Errorf(codes.FailedPrecondition, "no processor configured for step %d", eventState.GetStepId())
	}

	if !processor.IsDelayed() {
		s.log.Errorf("Processor is not a delayed processor for step %d", eventState.GetStepId())
		return nil, status.Errorf(codes.FailedPrecondition, "processor is not a delayed processor for step %d", eventState.GetStepId())
	}

	// Step 4: Resolve how long to hold this event, and schedule it.
	//
	// The configured duration is the default; this run's payload may override
	// it with an absolute instant or its own duration, which is what lets one
	// saved workflow wait until a time that differs per run.
	now := time.Now()
	carried, err := carriedPayload(ctx, event, step, s.getEvent)
	if err != nil {
		s.log.Errorf("Failed to resolve inputs for step %d: %v", eventState.GetStepId(), err)
		return nil, status.Errorf(codes.Internal, "failed to resolve inputs for step %d: %v", eventState.GetStepId(), err)
	}
	delay, source, err := resolveDelay(processor.DelayDurationMs(), carried, now)
	if err != nil {
		s.log.Errorf("Invalid delay for step %d: %v", eventState.GetStepId(), err)
		return nil, status.Errorf(codes.InvalidArgument, "invalid delay for step %d: %v", eventState.GetStepId(), err)
	}
	durationMs := uint64(delay / time.Millisecond)
	s.log.Infof("Delaying step %s by %v (from %s)", step.Name(), delay, source)

	executionTime := now.Add(delay)

	// Capture tenant metadata from the request context for use when the
	// event fires. Org role is included so admin-only downstream calls
	// (e.g. registering a sub-workflow config) succeed when the delayed
	// event eventually executes.
	var tenantMD metadata.MD
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		orgID := firstMetadataValue(md, auth.HeaderOrgID)
		userID := firstMetadataValue(md, auth.HeaderUserID)
		orgRole := firstMetadataValue(md, auth.HeaderOrgRole)
		if orgID != "" {
			tenantMD = metadata.Pairs(
				auth.HeaderOrgID, orgID,
				auth.HeaderUserID, userID,
				auth.HeaderOrgRole, orgRole,
			)
		}
	}

	scheduled := &scheduledEvent{
		executionTime: executionTime,
		eventId:       event.GetEventId(),
		event:         event,
		eventState:    eventState,
		durationMs:    durationMs,
		scheduledAt:   now,
		tenantMD:      tenantMD,
		carried:       carried,
	}

	s.mu.Lock()
	// Check if this event will become the earliest
	earliest, hasEarliest := s.tree.Min()
	isNewEarliest := !hasEarliest || scheduled.executionTime.Before(earliest.executionTime)

	s.tree.ReplaceOrInsert(scheduled)
	s.eventIndex[event.GetEventId()] = scheduled

	// Reset timer if this is the new earliest event
	if isNewEarliest {
		s.resetTimerLocked()
	}
	s.mu.Unlock()

	s.log.Infof("Scheduled event %s for execution at %v (delay: %d ms)",
		event.GetEventId(), executionTime, durationMs)

	return &services_pb.ProcessEventResponse{}, nil
}

// CancelProcessing cancels a scheduled delayed event.
func (s *delayedProcessorServer) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "event_id is required")
	}

	s.log.Infof("Received CancelProcessing request for delayed event_id: %s", eventId)

	s.mu.Lock()
	scheduled, found := s.eventIndex[eventId]
	wasEarliest := false
	if found {
		// Check if this was the earliest event
		earliest, hasEarliest := s.tree.Min()
		wasEarliest = hasEarliest && earliest.eventId == eventId

		s.tree.Delete(scheduled)
		delete(s.eventIndex, eventId)

		// Reset timer if we removed the earliest event
		if wasEarliest {
			s.resetTimerLocked()
		}
	}
	s.mu.Unlock()

	if !found {
		s.log.Infof("Delayed event %s not found in schedule", eventId)
		return nil, status.Errorf(codes.NotFound, "event %s is not currently scheduled", eventId)
	}

	s.log.Infof("Cancelled delayed event_id: %s", eventId)
	return &services_pb.CancelProcessingResponse{}, nil
}

// processLoop waits for context cancellation and cleans up the timer
func (s *delayedProcessorServer) processLoop() {
	s.log.Info("Started delayed processor with timer-based scheduling")

	<-s.service.ctx.Done()

	// Clean up timer on shutdown
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.mu.Unlock()

	s.log.Info("Delayed processor shutting down")
}

// resetTimerLocked resets the timer to fire when the earliest event should be processed.
// Must be called with s.mu held.
func (s *delayedProcessorServer) resetTimerLocked() {
	// Stop existing timer if any
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}

	// Get the earliest event
	earliest, ok := s.tree.Min()
	if !ok {
		// No events scheduled, no timer needed
		return
	}

	// Calculate duration until execution
	duration := time.Until(earliest.executionTime)
	if duration < 0 {
		duration = 0
	}

	s.log.Debugf("Setting timer for %v (earliest event: %s at %v)",
		duration, earliest.eventId, earliest.executionTime)

	// Set timer to fire when earliest event is ready
	s.timer = time.AfterFunc(duration, s.onTimerFired)
}

// onTimerFired is called when the timer fires, indicating an event is ready
func (s *delayedProcessorServer) onTimerFired() {
	// Check if context is cancelled
	select {
	case <-s.service.ctx.Done():
		return
	default:
	}

	s.processReadyEvents()
}

// processReadyEvents processes all events whose execution time has passed
func (s *delayedProcessorServer) processReadyEvents() {
	now := time.Now()
	var toProcess []*scheduledEvent

	// Collect and remove ready events under lock
	s.mu.Lock()
	s.tree.Ascend(func(item *scheduledEvent) bool {
		if item.executionTime.After(now) {
			return false // stop iteration, remaining events are in the future
		}
		toProcess = append(toProcess, item)
		return true
	})

	// Remove processed events from tree and index
	for _, item := range toProcess {
		s.tree.Delete(item)
		delete(s.eventIndex, item.eventId)
	}

	// Reset timer for next earliest event
	s.resetTimerLocked()
	s.mu.Unlock()

	// Process events outside the lock
	for _, item := range toProcess {
		s.completeDelayedEvent(item)
	}
}

// completeDelayedEvent completes a delayed event by creating the output event and notifying the state engine
func (s *delayedProcessorServer) completeDelayedEvent(scheduled *scheduledEvent) {
	ctx := s.service.ctx
	if scheduled.tenantMD != nil {
		ctx = metadata.NewIncomingContext(ctx, scheduled.tenantMD)
	}
	eventId := scheduled.eventId

	s.log.Infof("Completing delayed event %s (scheduled at: %v, duration: %d ms)",
		eventId, scheduled.scheduledAt, scheduled.durationMs)

	// Step 1: Generate a new event ID for the output event
	outputEventId, err := s.generateEventId(ctx)
	if err != nil {
		s.log.Errorf("Failed to generate event ID for delayed event %s: %v", eventId, err)
		return
	}

	// Step 2: Create the output event with delay metadata. Propagate
	// workflow_cfg_id from the input so persistence-service's event
	// routing can route to durable storage for durable workflows.
	executedAt := time.Now()

	// The payload the step mapped in crosses the delay, so downstream steps —
	// and a sub-workflow hung off this step, whose entry event this becomes —
	// still see what the run is about. Delay metadata sits alongside it; a
	// carried field of the same name wins, since it is the caller's data.
	fields := map[string]*structpb.Value{
		"scheduled_at":   structpb.NewNumberValue(float64(scheduled.scheduledAt.UnixMilli())),
		"executed_at":    structpb.NewNumberValue(float64(executedAt.UnixMilli())),
		"duration_ms":    structpb.NewNumberValue(float64(scheduled.durationMs)),
		"delayed_result": structpb.NewStringValue("completed"),
	}
	for k, v := range scheduled.carried.GetFields() {
		fields[k] = v
	}

	outputEvent := &model_pb.Event{
		EventId: outputEventId,
		Ctime:   uint64(executedAt.UnixMilli()),
		Event:   &structpb.Struct{Fields: fields},
	}
	if cfgID := scheduled.event.GetWorkflowCfgId(); cfgID != "" {
		outputEvent.Workflow = &model_pb.Event_WorkflowCfgId{WorkflowCfgId: cfgID}
	}

	// Step 3: Create the output event state
	outputEventState := &model_pb.EventState{
		EventId:    outputEventId,
		WorkflowId: scheduled.eventState.GetWorkflowId(),
		StepId:     scheduled.eventState.GetStepId(),
		Mtime:      executedAt.UnixMilli(),
	}

	// Step 4: Store the output event
	if err := s.storeEvent(ctx, outputEvent); err != nil {
		s.log.Errorf("Failed to store output event for delayed event %s: %v", eventId, err)
		return
	}

	// Step 5: Store the output event state
	if err := s.storeEventState(ctx, outputEventState); err != nil {
		s.log.Errorf("Failed to store output event state for delayed event %s: %v", eventId, err)
		return
	}

	// Step 6: Notify the state engine
	if err := s.handleEventStateUpdate(ctx, outputEventState); err != nil {
		s.log.Errorf("Failed to handle event state update for delayed event %s: %v", eventId, err)
		return
	}

	s.log.Infof("Delayed event completed: input_event_id=%s, output_event_id=%s", eventId, outputEventId)
}

// validateRequest validates the event and event state in the request.
func (s *delayedProcessorServer) validateRequest(event *model_pb.Event, eventState *model_pb.EventState) error {
	if event == nil {
		return fmt.Errorf("event is required")
	}
	if eventState == nil {
		return fmt.Errorf("event_state is required")
	}
	if event.GetEventId() == "" {
		return fmt.Errorf("event.event_id is required")
	}
	if eventState.GetWorkflowId() == "" {
		return fmt.Errorf("event_state.workflow_id is required")
	}
	if eventState.GetStepId() == 0 {
		return fmt.Errorf("event_state.step_id is required (must be > 0)")
	}
	return nil
}

// getWorkflowConfiguration retrieves the workflow configuration for the given event state.
func (s *delayedProcessorServer) getWorkflowConfiguration(ctx context.Context, eventState *model_pb.EventState) (*configs.Workflow, error) {
	// First, get the workflow state to find the workflow_cfg_id
	workflowStateStore := s.service.workflowStateStore
	if workflowStateStore == nil {
		return nil, fmt.Errorf("workflow state store not configured")
	}

	workflowStateResp, err := workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: eventState.GetWorkflowId(),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get workflow state: %w", err)
	}

	workflowState := workflowStateResp.GetWorkflowState()
	if workflowState == nil {
		return nil, fmt.Errorf("workflow state not found for workflow_id: %s", eventState.GetWorkflowId())
	}

	workflowCfgId := workflowState.GetWorkflowCfgId()
	if workflowCfgId == "" {
		return nil, fmt.Errorf("workflow_cfg_id not set in workflow state")
	}

	// Now get the workflow configuration
	configStore := s.service.configurationStore
	if configStore == nil {
		return nil, fmt.Errorf("configuration store not configured")
	}

	cfgResp, err := configStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: workflowCfgId,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get workflow configuration: %w", err)
	}

	workflowCfgProto := cfgResp.GetWorkflowCfg()
	if workflowCfgProto == nil {
		return nil, fmt.Errorf("workflow configuration not found for workflow_cfg_id: %s", workflowCfgId)
	}

	// Resolve processor_id references to inline processor definitions
	// Convert proto to typed Workflow config, resolving processor_id references
	// against the store without modifying the proto.
	workflowCfg, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, configStore)
	if err != nil {
		return nil, fmt.Errorf("failed to create workflow config: %w", err)
	}

	return workflowCfg, nil
}

// generateEventId generates a new unique event ID using the IdGenerator service.
func (s *delayedProcessorServer) generateEventId(ctx context.Context) (string, error) {
	idGenerator := s.service.idGenerator
	if idGenerator == nil {
		return "", fmt.Errorf("id generator not configured")
	}

	resp, err := idGenerator.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		return "", fmt.Errorf("failed to generate ID: %w", err)
	}

	return resp.GetId(), nil
}

// getEvent reads one event by id using the EventService.
func (s *delayedProcessorServer) getEvent(ctx context.Context, eventId string) (*model_pb.Event, error) {
	eventStore := s.service.eventStore
	if eventStore == nil {
		return nil, fmt.Errorf("event store not configured")
	}

	resp, err := eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: eventId})
	if err != nil {
		return nil, fmt.Errorf("failed to get event: %w", err)
	}

	return resp.GetEvent(), nil
}

// storeEvent persists the event using the EventService.
func (s *delayedProcessorServer) storeEvent(ctx context.Context, event *model_pb.Event) error {
	eventStore := s.service.eventStore
	if eventStore == nil {
		return fmt.Errorf("event store not configured")
	}

	_, err := eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{
		Event: event,
	})
	if err != nil {
		return fmt.Errorf("failed to store event: %w", err)
	}

	s.log.Infof("Stored delayed output event with ID: %s", event.GetEventId())
	return nil
}

// storeEventState persists the event state using the EventService.
func (s *delayedProcessorServer) storeEventState(ctx context.Context, eventState *model_pb.EventState) error {
	eventStore := s.service.eventStore
	if eventStore == nil {
		return fmt.Errorf("event store not configured")
	}

	_, err := eventStore.StoreEventState(ctx, &services_pb.StoreEventStateRequest{
		EventState: eventState,
	})
	if err != nil {
		return fmt.Errorf("failed to store event state: %w", err)
	}

	s.log.Infof("Stored delayed output event state with ID: %s", eventState.GetEventId())
	return nil
}

// handleEventStateUpdate calls the StateEngineService to handle the event state update.
// The client is resolved from the workflow_id on the event state so the call
// lands on the shard that owns the workflow.
func (s *delayedProcessorServer) handleEventStateUpdate(ctx context.Context, eventState *model_pb.EventState) error {
	picker := s.service.stateEnginePicker
	if picker == nil {
		return fmt.Errorf("state engine picker not configured")
	}
	stateEngine := picker(eventState.GetWorkflowId())
	if stateEngine == nil {
		return fmt.Errorf("state engine picker returned nil client for workflow %s", eventState.GetWorkflowId())
	}

	_, err := stateEngine.HandleEventStateUpdate(ctx, &services_pb.HandleEventStateUpdateRequest{
		EventState: eventState,
	})
	if err != nil {
		return fmt.Errorf("failed to handle event state update: %w", err)
	}

	s.log.Infof("Handled delayed event state update for event ID: %s, workflow ID: %s",
		eventState.GetEventId(), eventState.GetWorkflowId())
	return nil
}

func firstMetadataValue(md metadata.MD, key string) string {
	if vals := md.Get(key); len(vals) > 0 {
		return vals[0]
	}
	return ""
}
