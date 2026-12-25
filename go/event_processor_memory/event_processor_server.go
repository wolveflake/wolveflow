// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// eventProcessorServer implements the EventProcessor gRPC server
type eventProcessorServer struct {
	services_pb.UnimplementedEventProcessorServer
	service      *EventProcessorService
	lambdaCaller *LambdaCaller
	log          *zap.SugaredLogger

	// activeEvents tracks events currently being processed with their cancel functions.
	// Key is the event_id, value is the cancel function to stop processing.
	activeEvents   map[string]context.CancelFunc
	activeEventsMu sync.RWMutex
}

// newEventProcessorServer creates a new eventProcessorServer instance
func newEventProcessorServer(service *EventProcessorService) *eventProcessorServer {
	return &eventProcessorServer{
		service:      service,
		lambdaCaller: NewLambdaCaller(service.httpClient),
		log:          logger.S(),
		activeEvents: make(map[string]context.CancelFunc),
	}
}

// ProcessEvent is the durability-aware entry point called by frontend and
// state-engine. For durable workflows it persists the event to the WAL and
// returns — the durable dispatcher drives lambda invocation via ExecuteEvent.
// For non-durable workflows it runs the lambda synchronously in-process.
func (s *eventProcessorServer) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	s.log.Infof("Received ProcessEvent request")

	event := req.GetEvent()
	eventState := req.GetEventState()

	if err := s.validateRequest(event, eventState); err != nil {
		s.log.Errorf("Validation failed: %v", err)
		return nil, status.Errorf(codes.InvalidArgument, "validation failed: %v", err)
	}

	s.log.Infof("Processing event ID: %s for workflow: %s, step: %d",
		event.GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId())

	workflowCfg, err := s.getWorkflowConfiguration(ctx, eventState)
	if err != nil {
		s.log.Errorf("Failed to get workflow configuration: %v", err)
		return nil, status.Errorf(codes.NotFound, "failed to get workflow configuration: %v", err)
	}

	// Durable workflows: persist to the WAL and return. The durable dispatcher
	// will call ExecuteEvent to run the lambda. This prevents duplicate
	// lambda invocation across the sync and consumer paths.
	if workflowCfg.IsDurable() {
		if err := s.persistForWAL(ctx, event, eventState, workflowCfg.Id()); err != nil {
			return nil, err
		}
		s.log.Infow("Durable event persisted to WAL; the durable dispatcher will execute it",
			"event_id", event.GetEventId())
		return &services_pb.ProcessEventResponse{}, nil
	}

	// Non-durable workflows: run the lambda synchronously in-process.
	if err := s.launchProcessing(ctx, event, eventState, workflowCfg); err != nil {
		return nil, err
	}
	return &services_pb.ProcessEventResponse{}, nil
}

// ExecuteEvent runs the lambda and advances state on a pre-hydrated event
// unconditionally. The durable dispatch path calls this after delivery from the WAL —
// durability has already been established by virtue of the event coming off
// the WAL, so this does not loop back through the WAL publish.
func (s *eventProcessorServer) ExecuteEvent(ctx context.Context, req *services_pb.ExecuteEventRequest) (*services_pb.ExecuteEventResponse, error) {
	s.log.Infof("Received ExecuteEvent request")

	event := req.GetEvent()
	eventState := req.GetEventState()

	if err := s.validateRequest(event, eventState); err != nil {
		s.log.Errorf("Validation failed: %v", err)
		return nil, status.Errorf(codes.InvalidArgument, "validation failed: %v", err)
	}

	s.log.Infof("Executing event ID: %s for workflow: %s, step: %d",
		event.GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId())

	workflowCfg, err := s.getWorkflowConfiguration(ctx, eventState)
	if err != nil {
		s.log.Errorf("Failed to get workflow configuration: %v", err)
		return nil, status.Errorf(codes.NotFound, "failed to get workflow configuration: %v", err)
	}

	if err := s.launchProcessing(ctx, event, eventState, workflowCfg); err != nil {
		return nil, err
	}
	return &services_pb.ExecuteEventResponse{}, nil
}

// launchProcessing resolves the step + processor and spawns processEventAsync.
// Shared by ProcessEvent (non-durable branch) and ExecuteEvent.
func (s *eventProcessorServer) launchProcessing(ctx context.Context, event *model_pb.Event, eventState *model_pb.EventState, workflowCfg *configs.Workflow) error {
	s.log.Infof("Found workflow configuration: %s", workflowCfg.Name())

	step, err := workflowCfg.StepById(eventState.GetStepId())
	if err != nil {
		s.log.Errorf("Step not found: %v", err)
		return status.Errorf(codes.NotFound, "step %d not found in workflow: %v", eventState.GetStepId(), err)
	}

	processor := step.Processor
	if processor == nil {
		s.log.Errorf("No processor configured for step %d", eventState.GetStepId())
		return status.Errorf(codes.FailedPrecondition, "no processor configured for step %d", eventState.GetStepId())
	}

	// IntegrationProcessor is dispatched through the same path as HTTP — the
	// configs layer synthesizes a Lambda from the registry's LambdaTarget URL,
	// so processor.Lambdas is populated and the rest of this function works
	// identically.
	if !processor.IsHTTP() && !processor.IsIntegration() {
		s.log.Errorf("Processor type not supported for step %d: %v", eventState.GetStepId(), processor.Type())
		return status.Errorf(codes.Unimplemented, "processor type %v not yet implemented for step %d", processor.Type(), eventState.GetStepId())
	}

	s.log.Infof("Found step: %s with %d lambda(s), max_retries: %d",
		step.Name(), len(processor.Lambdas), processor.MaxRetries())

	// Capture tenant metadata from the request context so the async goroutine
	// can forward it to downstream gRPC calls. Org role is included so that
	// downstream admin-only calls (e.g. registering an inline sub-workflow
	// config returned by a lambda) authorize correctly.
	var tenantMD metadata.MD
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		tenantMD = metadata.Pairs(
			auth.HeaderOrgID, firstMetadataValue(md, auth.HeaderOrgID),
			auth.HeaderUserID, firstMetadataValue(md, auth.HeaderUserID),
			auth.HeaderOrgRole, firstMetadataValue(md, auth.HeaderOrgRole),
		)
	}

	parentSpanCtx := trace.SpanContextFromContext(ctx)

	go s.processEventAsync(event, eventState, step, processor, workflowCfg.BranchTargetsByInput(step.Id()), workflowCfg.Id(), tenantMD, parentSpanCtx)

	s.log.Infof("Event processing started in background for event_id: %s", event.GetEventId())
	return nil
}

// persistForWAL durably records the input event and state so the durable dispatcher
// can later call ExecuteEvent against the same Event/EventState. StoreEvent is
// log-first — it publishes the event_id to
// the WAL before the durable write, which is what makes this branch safe.
//
// The routing layer in persistence-service decides durable vs memory via
// req.Event.WorkflowCfgId, so we stamp it here if the caller hasn't already —
// otherwise durable workflows silently fall through to the in-memory store
// and the WAL publish never happens.
func (s *eventProcessorServer) persistForWAL(ctx context.Context, event *model_pb.Event, eventState *model_pb.EventState, workflowCfgID string) error {
	if event.GetWorkflowCfgId() == "" && workflowCfgID != "" {
		event.Workflow = &model_pb.Event_WorkflowCfgId{WorkflowCfgId: workflowCfgID}
	}
	// PublishToWal=true: this is an input event meant to trigger step execution
	// via the durable dispatch path. Without this flag, StoreEvent is storage-
	// only and no consumer would pick the event up.
	if _, err := s.service.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: event, PublishToWal: true}); err != nil {
		s.log.Errorw("Failed to store event for WAL", "event_id", event.GetEventId(), "error", err)
		return status.Errorf(codes.Internal, "failed to persist event to WAL: %v", err)
	}
	if _, err := s.service.eventStore.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: eventState}); err != nil {
		s.log.Errorw("Failed to store event state for WAL", "event_id", event.GetEventId(), "error", err)
		return status.Errorf(codes.Internal, "failed to persist event state to WAL: %v", err)
	}
	return nil
}

// CancelProcessing cancels processing of an event that is currently in progress.
// If the event is found in active processing, its context will be cancelled,
// which will interrupt any ongoing lambda calls with retry logic.
// Returns NotFound error if the event is not currently being processed.
func (s *eventProcessorServer) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "event_id is required")
	}

	s.log.Infof("Received CancelProcessing request for event_id: %s", eventId)

	s.activeEventsMu.RLock()
	cancel, found := s.activeEvents[eventId]
	s.activeEventsMu.RUnlock()

	if !found {
		s.log.Infof("Event %s not found in active processing", eventId)
		return nil, status.Errorf(codes.NotFound, "event %s is not currently being processed", eventId)
	}

	// Cancel the context, which will interrupt the lambda call
	cancel()

	s.log.Infof("Cancellation requested for event_id: %s", eventId)

	return &services_pb.CancelProcessingResponse{}, nil
}

// processEventAsync handles the lambda call and response processing in the background.
// This runs asynchronously after ProcessEvent returns.
func (s *eventProcessorServer) processEventAsync(event *model_pb.Event, eventState *model_pb.EventState, step *configs.Step, processor *configs.Processor, branchTargets []configs.BranchTarget, workflowCfgId string, tenantMD metadata.MD, parentSpanCtx trace.SpanContext) {
	eventId := event.GetEventId()

	// Create a cancellable context for this event's processing, with tenant metadata
	// so downstream gRPC calls (via ForwardTenantInterceptor) can forward it.
	ctx, cancel := context.WithCancel(s.service.ctx)
	if tenantMD != nil {
		ctx = metadata.NewIncomingContext(ctx, tenantMD)
	}

	// Restore trace context from the parent RPC and create a step-level span.
	if parentSpanCtx.IsValid() {
		ctx = trace.ContextWithRemoteSpanContext(ctx, parentSpanCtx)
	}
	ctx, span := otel.Tracer("wolveflow.event_processor").Start(ctx, "step.process",
		trace.WithAttributes(
			attribute.String("workflow.id", eventState.GetWorkflowId()),
			attribute.String("event.id", eventId),
			attribute.Int64("step.id", int64(eventState.GetStepId())),
			attribute.String("step.name", step.Name()),
		),
	)
	defer span.End()

	// Register the cancel function so CancelEvent can use it
	s.activeEventsMu.Lock()
	s.activeEvents[eventId] = cancel
	s.activeEventsMu.Unlock()

	// Ensure cleanup when processing completes (success or failure)
	defer func() {
		s.activeEventsMu.Lock()
		delete(s.activeEvents, eventId)
		s.activeEventsMu.Unlock()
		cancel() // Always call cancel to release resources
	}()

	s.log.Infof("Starting async processing for event_id: %s", eventId)

	// Step 4 & 5: Send event to the Lambda for processing with retry logic and wait for response.
	// Convert structpb.Struct to JSON bytes for the HTTP call
	eventPayloadStruct := event.GetEvent()
	var eventPayload []byte
	var err error
	if eventPayloadStruct != nil {
		// Populate input events: replace event IDs in "inputs" map with actual event payloads
		if err := s.populateInputEvents(ctx, eventPayloadStruct); err != nil {
			span.RecordError(err)
			span.SetStatus(otelcodes.Error, "failed to populate input events")
			s.log.Errorf("Failed to populate input events for event_id %s: %v", eventId, err)
			s.reportStepFailure(ctx, eventState, fmt.Sprintf("failed to populate input events: %v", err))
			return
		}

		// Apply input mappings: extract fields from input step outputs into the "input" struct
		if err := applyInput(eventPayloadStruct, step); err != nil {
			s.log.Warnf("Failed to apply input for event_id %s: %v", eventId, err)
		}

		// Lazy-refresh integration tokens just before we resolve secrets, so the
		// freshly-rotated access_token (if any) flows into config.
		// MaybeRefresh is a no-op for non-IntegrationProcessors and for tokens
		// not near expiry; on refresh failure it logs and returns the original.
		processorProto := processor.Proto()
		if s.service.integrationsMgr != nil {
			processorProto = s.service.integrationsMgr.MaybeRefresh(ctx, processorProto)
		}

		// Inject processor configuration values (including resolved secrets) into "config".
		configValues, err := s.buildLambdaConfig(ctx, processorProto)
		if err != nil {
			// A missing or unresolvable secret is permanent for this run: report
			// it so the state engine applies the step's failure policy instead of
			// leaving the step in progress until the watchdog fires.
			s.log.Errorf("Failed to resolve processor configuration for event_id %s: %v", eventId, err)
			s.reportStepFailure(ctx, eventState, fmt.Sprintf("failed to resolve processor configuration: %v", err))
			return
		}
		if len(branchTargets) > 0 {
			if configValues == nil {
				configValues = &structpb.Struct{Fields: make(map[string]*structpb.Value)}
			}
			configValues.Fields["routes"] = branchRoutesValue(branchTargets)
		}
		if configValues != nil {
			if eventPayloadStruct.Fields == nil {
				eventPayloadStruct.Fields = make(map[string]*structpb.Value)
			}
			eventPayloadStruct.Fields["config"] = structpb.NewStructValue(configValues)
			s.log.Infof(
				"Injected processor config into event payload for event_id %s (secret_fields=%d)",
				eventId,
				len(processorProto.GetSecretConfigurationValues()),
			)
		}

		eventPayload, err = protojson.Marshal(eventPayloadStruct)
		if err != nil {
			s.log.Errorf("Failed to marshal event payload for event_id %s: %v", eventId, err)
			return
		}
	}
	response, err := s.lambdaCaller.CallLambdaWithRetry(ctx, processor, eventPayload)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, "lambda call failed")
		s.log.Errorf("Lambda call failed for event_id %s: %v", eventId, err)
		metrics.RecordLambdaError()
		s.reportStepFailure(ctx, eventState, fmt.Sprintf("lambda call failed after retries: %v", err))
		return
	}

	span.SetAttributes(attribute.Int("response.bytes", len(response)))
	s.log.Infof("Lambda returned %d bytes response for event_id: %s", len(response), eventId)
	metrics.RecordLambdaSuccess()

	// Step 6: Validate that the response is JSON compatible
	if err := s.validateJSONResponse(response); err != nil {
		s.log.Errorf("Lambda response is not valid JSON for event_id %s: %v", eventId, err)
		s.reportStepFailure(ctx, eventState, fmt.Sprintf("lambda returned invalid JSON: %v", err))
		return
	}

	// Step 7: Generate a new event ID for the output event
	outputEventId, err := s.generateEventId(ctx)
	if err != nil {
		s.log.Errorf("Failed to generate event ID for event_id %s: %v", eventId, err)
		return
	}

	// Step 8: Convert response bytes to structpb.Struct and construct the output Event message
	responseStruct := &structpb.Struct{}
	if err := protojson.Unmarshal(response, responseStruct); err != nil {
		s.log.Errorf("Failed to unmarshal lambda response to struct for event_id %s: %v", eventId, err)
		return
	}

	// Record lambda business errors in the trace span.
	// Lambdas return {"error": "..."} for business-level failures that don't cause gRPC errors.
	if errVal := responseStruct.GetFields()["error"]; errVal != nil {
		if errMsg := errVal.GetStringValue(); errMsg != "" {
			span.RecordError(fmt.Errorf("lambda error: %s", errMsg))
			span.SetStatus(otelcodes.Error, errMsg)
			span.SetAttributes(attribute.String("lambda.error", errMsg))
		}
	}

	// Stamp workflow_cfg_id so persistence-service's event router can
	// pick the durable backend for events on durable workflows. Without
	// it routing falls through to in-memory storage and events are lost
	// on pod restart.
	outputEvent := &model_pb.Event{
		EventId: outputEventId,
		Ctime:   uint64(time.Now().UnixMilli()),
		Event:   responseStruct,
		Workflow: &model_pb.Event_WorkflowCfgId{
			WorkflowCfgId: workflowCfgId,
		},
	}

	// Step 8.5: Check for sub-workflow configuration in lambda response
	// Lambda can return {"wolveflow": {"workflow_cfg_id": "..."}} or {"wolveflow": {"workflow_cfg": {...}}}
	var subWorkflowCfgId string
	var wolveflowControl *structpb.Struct
	if wolveflowVal := responseStruct.GetFields()["wolveflow"]; wolveflowVal != nil {
		wolveflowControl = wolveflowVal.GetStructValue()
		if wolveflowControl == nil {
			s.log.Errorf("Invalid workflow control for event_id %s: wolveflow must be an object", eventId)
			return
		}
		subWorkflowCfgId, err = s.handleSubWorkflowConfig(ctx, wolveflowControl, outputEvent, eventId)
		if err != nil {
			s.log.Errorf("Failed to handle sub-workflow config for event_id %s: %v", eventId, err)
			return
		}
	}
	selectedNextStepID, err := resolveSelectedBranch(wolveflowControl, branchTargets)
	if err != nil {
		s.log.Errorf("Failed to handle selected branch for event_id %s: %v", eventId, err)
		return
	}
	if subWorkflowCfgId != "" && selectedNextStepID != 0 {
		s.log.Errorf("Invalid workflow control for event_id %s: sub-workflow and branch are mutually exclusive", eventId)
		return
	}

	// Step 9: Construct the output EventState message
	// Note: WorkflowCfgId is intentionally NOT copied from input - it should only be set
	// when the lambda explicitly returns a sub-workflow to trigger
	outputEventState := &model_pb.EventState{
		EventId:    outputEventId,
		WorkflowId: eventState.GetWorkflowId(),
		StepId:     eventState.GetStepId(),
		Mtime:      time.Now().UnixMilli(),
	}

	// If sub-workflow was specified, set the workflow_cfg_id on the EventState
	if subWorkflowCfgId != "" {
		outputEventState.WorkflowCfgId = subWorkflowCfgId
		s.log.Infof("Event %s will trigger sub-workflow with config ID: %s", outputEventId, subWorkflowCfgId)
	}
	if selectedNextStepID != 0 {
		outputEventState.SelectedNextStepId = selectedNextStepID
		s.log.Infof("Event %s resolved selected branch to downstream step ID: %d", outputEventId, selectedNextStepID)
	}

	// Step 10: Persist the Event
	if err := s.storeEvent(ctx, outputEvent); err != nil {
		s.log.Errorf("Failed to store event for event_id %s: %v", eventId, err)
		return
	}

	// Step 11: Persist the EventState
	if err := s.storeEventState(ctx, outputEventState); err != nil {
		s.log.Errorf("Failed to store event state for event_id %s: %v", eventId, err)
		return
	}

	// Step 12: Call StateEngineService.HandleEventStateUpdate
	if err := s.handleEventStateUpdate(ctx, outputEventState); err != nil {
		s.log.Errorf("Failed to handle event state update for event_id %s: %v", eventId, err)
		return
	}

	s.log.Infof("Event processed successfully for event_id: %s, output_event_id: %s", eventId, outputEventId)
}

func branchRoutesValue(routes []configs.BranchTarget) *structpb.Value {
	values := make([]*structpb.Value, 0, len(routes))
	for _, route := range routes {
		values = append(values, structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
			"name":        structpb.NewStringValue(route.Branch.GetName()),
			"description": structpb.NewStringValue(route.Branch.GetDescription()),
		}}))
	}
	return structpb.NewListValue(&structpb.ListValue{Values: values})
}

func resolveSelectedBranch(control *structpb.Struct, routes []configs.BranchTarget) (uint32, error) {
	if control == nil {
		if len(routes) > 0 {
			return 0, fmt.Errorf("branching processor response must select a branch")
		}
		return 0, nil
	}
	value := control.GetFields()["branch"]
	if value == nil {
		if len(routes) > 0 {
			return 0, fmt.Errorf("branching processor response must select a branch")
		}
		return 0, nil
	}
	branch := strings.TrimSpace(value.GetStringValue())
	if branch == "" {
		return 0, fmt.Errorf("branch must be a non-empty string")
	}
	for _, route := range routes {
		if strings.EqualFold(route.Branch.GetName(), branch) {
			return route.TargetStepID, nil
		}
	}
	return 0, fmt.Errorf("branch %q is not configured on a downstream dependency", branch)
}

func (s *eventProcessorServer) buildLambdaConfig(ctx context.Context, processor *model_pb.Processor) (*structpb.Struct, error) {
	if processor == nil {
		return nil, nil
	}

	merged := &structpb.Struct{Fields: map[string]*structpb.Value{}}

	if cfg := processor.GetConfigurationValues(); cfg != nil {
		for k, v := range cfg.GetFields() {
			merged.Fields[k] = v
		}
	}

	for key, sv := range processor.GetSecretConfigurationValues() {
		var (
			resolved string
			err      error
		)
		if s.service.secretStore != nil {
			resolveResp, resolveErr := s.service.secretStore.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: sv})
			if resolveErr != nil {
				return nil, fmt.Errorf("resolve secret config %q via secret service: %w", key, resolveErr)
			}
			resolved = resolveResp.GetValue()
		} else {
			resolved, err = s.service.secretResolver.ResolveSecret(ctx, sv)
		}
		if err != nil {
			return nil, fmt.Errorf("resolve secret config %q: %w", key, err)
		}
		merged.Fields[key] = structpb.NewStringValue(resolved)
	}

	if len(merged.GetFields()) == 0 {
		return nil, nil
	}
	return merged, nil
}

// handleSubWorkflowConfig processes the wolveflow configuration from lambda response.
// It handles both workflow_cfg_id (reference to existing config) and workflow_cfg (inline config).
// Returns the workflow_cfg_id to be used in EventState.
func (s *eventProcessorServer) handleSubWorkflowConfig(ctx context.Context, wolveflowStruct *structpb.Struct, outputEvent *model_pb.Event, eventId string) (string, error) {
	fields := wolveflowStruct.GetFields()

	// Case 1: workflow_cfg_id is provided (reference to existing configuration)
	if workflowCfgIdVal := fields["workflow_cfg_id"]; workflowCfgIdVal != nil {
		workflowCfgId := workflowCfgIdVal.GetStringValue()
		if workflowCfgId != "" {
			// Set the workflow_cfg_id on the Event
			outputEvent.Workflow = &model_pb.Event_WorkflowCfgId{
				WorkflowCfgId: workflowCfgId,
			}
			s.log.Infof("Lambda response for event_id %s contains workflow_cfg_id: %s", eventId, workflowCfgId)
			return workflowCfgId, nil
		}
	}

	// Case 2: workflow_cfg is provided (inline workflow configuration)
	if workflowCfgVal := fields["workflow_cfg"]; workflowCfgVal != nil {
		workflowCfgStruct := workflowCfgVal.GetStructValue()
		if workflowCfgStruct != nil {
			// Convert structpb to JSON then to proto
			workflowCfgBytes, err := protojson.Marshal(workflowCfgStruct)
			if err != nil {
				return "", fmt.Errorf("failed to marshal workflow_cfg: %w", err)
			}

			workflowCfgProto := &model_pb.Workflow{}
			if err := protojson.Unmarshal(workflowCfgBytes, workflowCfgProto); err != nil {
				return "", fmt.Errorf("failed to unmarshal workflow_cfg to proto: %w", err)
			}

			// Auto-generate ID if not provided
			if workflowCfgProto.GetId() == "" {
				idResp, err := s.service.idGenerator.Next(ctx, &services_pb.NextIdRequest{})
				if err != nil {
					return "", fmt.Errorf("failed to generate workflow config ID: %w", err)
				}
				workflowCfgProto.Id = idResp.GetId()
				s.log.Infof("Auto-generated workflow config ID: %s for event_id %s", workflowCfgProto.Id, eventId)
			}

			// Set type to DYNAMIC for configs returned by lambda, including the event_id for tracking
			workflowCfgProto.Type = &model_pb.Workflow_Dynamic_{Dynamic: &model_pb.Workflow_Dynamic{EventId: eventId}}

			// Resolve processor_id references and validate the workflow configuration
			if _, err := configs.NewWorkflowResolved(ctx, workflowCfgProto, s.service.configurationStore); err != nil {
				return "", fmt.Errorf("invalid workflow configuration: %w", err)
			}

			// Store the workflow configuration
			if s.service.configurationStore != nil {
				_, err := s.service.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
					WorkflowCfg: workflowCfgProto,
				})
				if err != nil {
					return "", fmt.Errorf("failed to store workflow configuration: %w", err)
				}
				s.log.Infof("Stored workflow configuration with ID: %s for event_id %s", workflowCfgProto.Id, eventId)
			}

			// Set the workflow_cfg on the Event
			outputEvent.Workflow = &model_pb.Event_WorkflowCfg{
				WorkflowCfg: workflowCfgProto,
			}

			s.log.Infof("Lambda response for event_id %s contains inline workflow_cfg with ID: %s", eventId, workflowCfgProto.Id)
			return workflowCfgProto.Id, nil
		}
	}

	// No sub-workflow configuration found
	return "", nil
}

// validateJSONResponse checks if the response bytes are valid JSON.
func (s *eventProcessorServer) validateJSONResponse(response []byte) error {
	if len(response) == 0 {
		return fmt.Errorf("empty response")
	}
	var js json.RawMessage
	if err := json.Unmarshal(response, &js); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

// generateEventId generates a new unique event ID using the IdGenerator service.
func (s *eventProcessorServer) generateEventId(ctx context.Context) (string, error) {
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

// getEvent retrieves an event by its ID using the EventService.
func (s *eventProcessorServer) getEvent(ctx context.Context, eventId string) (*model_pb.Event, error) {
	eventStore := s.service.eventStore
	if eventStore == nil {
		return nil, fmt.Errorf("event store not configured")
	}

	resp, err := eventStore.GetEvent(ctx, &services_pb.GetEventRequest{
		EventId: eventId,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get event: %w", err)
	}

	return resp.GetEvent(), nil
}

// populateInputEvents iterates through the "inputs" map in the event payload,
// fetches the actual events by their IDs, and replaces the IDs with the event payloads.
// This allows lambdas to receive actual event data rather than just event IDs.
// The event payload uses the flat WolveflowRequest structure with inputs at the top level.
func (s *eventProcessorServer) populateInputEvents(ctx context.Context, eventPayload *structpb.Struct) error {
	if eventPayload == nil {
		return nil
	}

	fields := eventPayload.GetFields()
	if fields == nil {
		return nil
	}

	// Get "inputs" field directly at top level (flat WolveflowRequest structure)
	inputsValue, exists := fields["inputs"]
	if !exists {
		return nil
	}

	inputsStruct := inputsValue.GetStructValue()
	if inputsStruct == nil {
		return nil
	}

	inputsFields := inputsStruct.GetFields()
	if inputsFields == nil {
		return nil
	}

	// Iterate through inputs and replace event IDs with actual event payloads
	for inputName, inputValue := range inputsFields {
		eventId := inputValue.GetStringValue()
		if eventId == "" {
			// Skip non-string values or empty IDs
			continue
		}

		// Fetch the actual event by ID
		inputEvent, err := s.getEvent(ctx, eventId)
		if err != nil {
			return fmt.Errorf("failed to get input event for '%s' (event_id: %s): %w", inputName, eventId, err)
		}

		// Get the event payload from the fetched event
		inputEventPayload := inputEvent.GetEvent()
		if inputEventPayload == nil {
			// If the event has no payload, use an empty struct
			inputEventPayload = &structpb.Struct{Fields: make(map[string]*structpb.Value)}
		}

		// Replace the event ID with the actual event payload
		inputsFields[inputName] = structpb.NewStructValue(inputEventPayload)

		s.log.Debugf("Populated input '%s' with event payload (event_id: %s)", inputName, eventId)
	}

	s.log.Infof("Populated %d input events with actual payloads", len(inputsFields))
	return nil
}

// storeEvent persists the event using the EventService.
func (s *eventProcessorServer) storeEvent(ctx context.Context, event *model_pb.Event) error {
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

	s.log.Infof("Stored event with ID: %s", event.GetEventId())
	return nil
}

// storeEventState persists the event state using the EventService.
// reportStepFailure tells the state engine that this step's execution failed
// permanently so it can apply the step's failure policy. Without this report
// the step would sit in EVENT_IN_PROGRESS forever and the run would silently
// stall. Best-effort: a failed report is logged, and the liveness gap is the
// same as before this mechanism existed.
func (s *eventProcessorServer) reportStepFailure(ctx context.Context, eventState *model_pb.EventState, errMsg string) {
	failure := &model_pb.EventState{
		EventId:    eventState.GetEventId(),
		WorkflowId: eventState.GetWorkflowId(),
		StepId:     eventState.GetStepId(),
		Mtime:      time.Now().UnixMilli(),
		Error:      errMsg,
	}
	if err := s.handleEventStateUpdate(ctx, failure); err != nil {
		s.log.Errorf("Failed to report step failure for event_id %s (workflow %s step %d): %v",
			eventState.GetEventId(), eventState.GetWorkflowId(), eventState.GetStepId(), err)
	}
}

func (s *eventProcessorServer) storeEventState(ctx context.Context, eventState *model_pb.EventState) error {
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

	s.log.Infof("Stored event state with ID: %s", eventState.GetEventId())
	return nil
}

// handleEventStateUpdate calls the StateEngineService to handle the event state update.
// The client is resolved from the workflow_id on the event state so the call
// lands on the shard that owns the workflow.
func (s *eventProcessorServer) handleEventStateUpdate(ctx context.Context, eventState *model_pb.EventState) error {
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

	s.log.Infof("Handled event state update for event ID: %s, workflow ID: %s",
		eventState.GetEventId(), eventState.GetWorkflowId())
	return nil
}

// validateRequest validates the event and event state in the request.
func (s *eventProcessorServer) validateRequest(event *model_pb.Event, eventState *model_pb.EventState) error {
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
func (s *eventProcessorServer) getWorkflowConfiguration(ctx context.Context, eventState *model_pb.EventState) (*configs.Workflow, error) {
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

// navigateDotPath traverses a structpb.Value following a dot-delimited path.
// For example, given path "nested.field", it navigates value -> "nested" -> "field".
func navigateDotPath(value *structpb.Value, dotPath string) (*structpb.Value, error) {
	segments := strings.Split(dotPath, ".")
	current := value
	for _, seg := range segments {
		s := current.GetStructValue()
		if s == nil {
			return nil, fmt.Errorf("cannot navigate into non-struct value at segment %q", seg)
		}
		next, exists := s.GetFields()[seg]
		if !exists {
			return nil, fmt.Errorf("field %q not found", seg)
		}
		current = next
	}
	return current, nil
}

// applyInput extracts fields from input step outputs based on the step's
// input configuration and places them into a dedicated "input" struct on the event payload.
// Missing source fields are logged and skipped (graceful degradation).
func applyInput(eventPayload *structpb.Struct, step *configs.Step) error {
	mappings := step.InputMappings()
	if len(mappings) == 0 {
		return nil
	}

	fields := eventPayload.GetFields()
	if fields == nil {
		return nil
	}

	// Get the "inputs" map which contains populated input step outputs keyed by step name
	inputsValue, exists := fields["inputs"]
	if !exists {
		return nil
	}
	inputsStruct := inputsValue.GetStructValue()
	if inputsStruct == nil {
		return nil
	}

	// Build a dedicated "input" struct for the mapped fields
	inputFields := make(map[string]*structpb.Value)

	log := logger.S()
	for dst, src := range mappings {
		// Split src on first "." to get step name and path
		parts := strings.SplitN(src, ".", 2)
		if len(parts) < 2 {
			continue
		}
		srcStepName := parts[0]
		srcPath := parts[1]

		// Look up the input step output
		stepOutput, exists := inputsStruct.GetFields()[srcStepName]
		if !exists {
			log.Warnf("Input src step %q not found in inputs, skipping mapping %q -> %q", srcStepName, src, dst)
			continue
		}

		// Navigate the dot path within the step output
		value, err := navigateDotPath(stepOutput, srcPath)
		if err != nil {
			log.Warnf("Input src path %q not found: %v, skipping mapping %q -> %q", srcPath, err, src, dst)
			continue
		}

		inputFields[dst] = value
	}

	if len(inputFields) > 0 {
		fields["input"] = structpb.NewStructValue(&structpb.Struct{Fields: inputFields})
	}

	return nil
}

func firstMetadataValue(md metadata.MD, key string) string {
	if vals := md.Get(key); len(vals) > 0 {
		return vals[0]
	}
	return ""
}
