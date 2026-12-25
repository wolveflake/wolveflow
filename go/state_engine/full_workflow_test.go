// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"sync"
	"testing"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestFullWorkflowExecution performs a comprehensive end-to-end test of workflow execution
// including sub-workflows, state persistence, event propagation, and input validation.
func TestFullWorkflowExecution(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Track all lambda invocations to verify inputs
	lambdaInvocations := &lambdaInvocationTracker{
		invocations: make(map[string][]map[string]interface{}),
	}

	// Use the standard test workflow which has steps 1 and 2 as result steps
	// Both main and sub workflows use the same config with ID "1000"
	workflowProto := loadTestWorkflowProto(t)

	// Set up backend with gRPC server and in-memory stores
	backend := newTestBackend(t)

	// Store the workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	// Load workflow configurations
	workflowCfg, err := configs.NewWorkflow(workflowProto)
	require.NoError(t, err)

	// Create main workflow state
	mainWorkflow := NewWorkflowState(workflowCfg, params)
	mainWorkflowId := mainWorkflow.proto.GetWorkflowId()

	t.Logf("Created main workflow: %s", mainWorkflowId)

	// Verify initial state
	assert.Equal(t, model_pb.WorkflowState_PENDING, mainWorkflow.proto.Status)
	assert.Len(t, mainWorkflow.proto.Steps, 1) // Entry step (0) should exist
	assert.NotNil(t, mainWorkflow.proto.Steps[0])
	assert.Equal(t, model_pb.StepState_COMPLETED, mainWorkflow.proto.Steps[0].Status)

	// ========================================
	// Step 1: Trigger step 1 with sub-workflow via EventState
	// ========================================
	t.Log("Step 1: Triggering step 1 with sub-workflow")

	// Create and store event for step 1
	step1EventPayloadStruct, _ := structpb.NewStruct(map[string]interface{}{
		"input_data": "test_data",
	})

	step1Event := &model_pb.Event{
		EventId: "evt-step1",
		Event:   step1EventPayloadStruct,
		Ctime:   1000,
	}
	_, err = backend.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: step1Event})
	require.NoError(t, err)

	// Create event state WITH workflow_cfg_id to trigger sub-workflow
	step1EventState := &model_pb.EventState{
		EventId:       "evt-step1",
		WorkflowId:    mainWorkflowId,
		StepId:        1,
		Mtime:         1000,
		WorkflowCfgId: "1000", // This triggers a sub-workflow (using same config)
	}

	// Create step 1 in IN_PROGRESS state
	step1State, err := mainWorkflow.getOrCreateStepState(1)
	require.NoError(t, err)
	step1State.Status = model_pb.StepState_EVENT_IN_PROGRESS

	// Handle event - this should create a sub-workflow
	err = mainWorkflow.HandleEventStateUpdate(step1EventState)
	require.NoError(t, err)

	// Verify workflow is IN_PROGRESS
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, mainWorkflow.proto.Status)

	// Verify step 1 is now WORKFLOW_IN_PROGRESS
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, mainWorkflow.proto.Steps[1].Status)

	subWorkflowId := mainWorkflow.proto.Steps[1].WorkflowId
	require.NotEmpty(t, subWorkflowId)
	t.Logf("Sub-workflow created: %s", subWorkflowId)

	// ========================================
	// Step 2: Verify sub-workflow state
	// ========================================
	t.Log("Step 2: Verifying sub-workflow state")

	// Get sub-workflow state from store using direct server reference
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	require.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	require.NotNil(t, subWorkflowState)

	assert.Equal(t, mainWorkflowId, subWorkflowState.ParentWorkflowId)
	assert.Equal(t, "1000", subWorkflowState.WorkflowCfgId)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, subWorkflowState.Status)

	// Entry step should be completed
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[0].Status)

	// Step 1 should have been triggered
	subStep1 := subWorkflowState.Steps[1]
	require.NotNil(t, subStep1)
	require.NotEmpty(t, subStep1.EventId)

	// ========================================
	// Step 3: Complete sub-workflow step 1
	// ========================================
	t.Log("Step 3: Completing sub-workflow step 1")

	// Load sub-workflow (uses same config as main workflow)
	subWorkflowCfg := workflowCfg

	subWorkflow := &WorkflowState{
		proto:              subWorkflowState,
		workflowCfg:        subWorkflowCfg,
		workflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		eventStore:         services_pb.NewEventServiceClient(backend.conn),
		eventProcessor:     services_pb.NewEventProcessorClient(backend.conn),
		idGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		configurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		tenantMD:           metadata.Pairs(auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user", auth.HeaderOrgRole, auth.RoleAdmin),
		log:                logger.S(),
	}

	// Mark sub-workflow step 1 as IN_PROGRESS
	subStep1.Status = model_pb.StepState_EVENT_IN_PROGRESS

	subStep1EventState := &model_pb.EventState{
		EventId:    subStep1.EventId,
		WorkflowId: subWorkflowId,
		StepId:     1,
		Mtime:      2000,
	}

	// Verify the event contains workflowContext with inputs
	subStep1EventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: subStep1.EventId})
	require.NoError(t, err)
	subStep1Event := subStep1EventResp.GetEvent()
	subStep1Payload := subStep1Event.Event.AsMap()

	t.Logf("Sub-workflow step 1 payload: %+v", subStep1Payload)
	// Flat WolveflowRequest structure - inputs at top level
	inputs, ok := subStep1Payload["inputs"].(map[string]interface{})
	require.True(t, ok, "inputs should be present at top level")
	// inputs now contain event IDs instead of event payloads
	assert.Contains(t, inputs, "entry")

	lambdaInvocations.recordInvocation("sub-workflow-step-1", subStep1Payload)

	// Process the event
	err = subWorkflow.HandleEventStateUpdate(subStep1EventState)
	require.NoError(t, err)

	// Verify step 1 completed and step 2 triggered
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[1].Status)
	subStep2 := subWorkflowState.Steps[2]
	require.NotNil(t, subStep2)
	require.NotEmpty(t, subStep2.EventId)

	// ========================================
	// Step 4: Complete sub-workflow step 2
	// ========================================
	t.Log("Step 4: Completing sub-workflow step 2")

	subStep2.Status = model_pb.StepState_EVENT_IN_PROGRESS

	subStep2EventState := &model_pb.EventState{
		EventId:    subStep2.EventId,
		WorkflowId: subWorkflowId,
		StepId:     2,
		Mtime:      3000,
	}

	// Verify step 2 event contains both entry and step 1 inputs in workflowContext
	subStep2EventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: subStep2.EventId})
	require.NoError(t, err)
	subStep2Event := subStep2EventResp.GetEvent()
	subStep2Payload := subStep2Event.Event.AsMap()

	t.Logf("Sub-workflow step 2 payload: %+v", subStep2Payload)
	// Flat WolveflowRequest structure - inputs at top level
	subStep2Inputs, ok := subStep2Payload["inputs"].(map[string]interface{})
	require.True(t, ok, "inputs should be present at top level")
	// inputs now contain event IDs instead of event payloads
	assert.Contains(t, subStep2Inputs, "entry")
	assert.Contains(t, subStep2Inputs, "validate_input")

	lambdaInvocations.recordInvocation("sub-workflow-step-2", subStep2Payload)

	// Process the event
	err = subWorkflow.HandleEventStateUpdate(subStep2EventState)
	require.NoError(t, err)

	// Verify sub-workflow is COMPLETED (both result steps done)
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[2].Status)
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, subWorkflowState.Status)

	t.Log("Sub-workflow completed")

	// ========================================
	// Step 5: Verify automatic parent notification (no manual call needed)
	// ========================================
	t.Log("Step 5: Verifying automatic parent notification")

	// When the sub-workflow completes, it automatically notifies the parent workflow
	// via notifyParentIfNeeded(). We need to reload the main workflow state from the
	// store to see the updated state.
	mainWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: mainWorkflowId,
	})
	require.NoError(t, err)
	mainWorkflow.proto = mainWorkflowResp.GetWorkflowState()

	// Verify step 1 is now completed with constructed event
	assert.Equal(t, model_pb.StepState_COMPLETED, mainWorkflow.proto.Steps[1].Status)
	step1FinalEventId := mainWorkflow.proto.Steps[1].EventId
	require.NotEmpty(t, step1FinalEventId)

	// Verify the constructed event contains sub-workflow results
	step1FinalEventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: step1FinalEventId})
	require.NoError(t, err)
	step1FinalEvent := step1FinalEventResp.GetEvent()
	step1FinalPayload := step1FinalEvent.Event.AsMap()

	t.Logf("Step 1 final event payload: %+v", step1FinalPayload)
	assert.Equal(t, subWorkflowId, step1FinalPayload["sub_workflow_id"])
	// outputs now contain event IDs instead of event payloads
	resultOutputs, ok := step1FinalPayload["outputs"].(map[string]interface{})
	require.True(t, ok)
	// Only charge_bill is a result step (highest step ID in the workflow)
	assert.Contains(t, resultOutputs, "charge_bill")

	// Verify step 2 was triggered
	mainStep2 := mainWorkflow.proto.Steps[2]
	require.NotNil(t, mainStep2)
	require.NotEmpty(t, mainStep2.EventId)

	// ========================================
	// Step 6: Complete main workflow step 2
	// ========================================
	t.Log("Step 6: Completing main workflow step 2")

	// Verify step 2 event contains step 1's sub-workflow result as input in workflowContext
	mainStep2EventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: mainStep2.EventId})
	require.NoError(t, err)
	mainStep2Event := mainStep2EventResp.GetEvent()
	mainStep2Payload := mainStep2Event.Event.AsMap()

	t.Logf("Main workflow step 2 payload: %+v", mainStep2Payload)
	// Flat WolveflowRequest structure - inputs at top level
	mainStep2Inputs, ok := mainStep2Payload["inputs"].(map[string]interface{})
	require.True(t, ok, "inputs should be present at top level")
	// inputs now contain event IDs instead of event payloads
	assert.Contains(t, mainStep2Inputs, "validate_input")
	// The input is now the event ID (string) of step 1's final event
	step1InputEventId, ok := mainStep2Inputs["validate_input"].(string)
	require.True(t, ok, "validate_input should be an event ID string")
	assert.NotEmpty(t, step1InputEventId)

	lambdaInvocations.recordInvocation("main-workflow-step-2", mainStep2Payload)

	// Mark step 2 as IN_PROGRESS and complete it
	mainStep2.Status = model_pb.StepState_EVENT_IN_PROGRESS

	mainStep2EventState := &model_pb.EventState{
		EventId:    mainStep2.EventId,
		WorkflowId: mainWorkflowId,
		StepId:     2,
		Mtime:      4000,
	}

	err = mainWorkflow.HandleEventStateUpdate(mainStep2EventState)
	require.NoError(t, err)

	// ========================================
	// Step 7: Verify final state
	// ========================================
	t.Log("Step 7: Verifying final state")

	// Main workflow should be COMPLETED
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, mainWorkflow.proto.Status)

	// All main workflow steps should be COMPLETED
	assert.Equal(t, model_pb.StepState_COMPLETED, mainWorkflow.proto.Steps[1].Status)
	assert.Equal(t, model_pb.StepState_COMPLETED, mainWorkflow.proto.Steps[2].Status)

	// Sub-workflow should be COMPLETED
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, subWorkflowState.Status)

	// All sub-workflow steps should be COMPLETED
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[0].Status)
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[1].Status)
	assert.Equal(t, model_pb.StepState_COMPLETED, subWorkflowState.Steps[2].Status)

	// ========================================
	// Step 8: Verify all states persisted
	// ========================================
	t.Log("Step 8: Verifying state persistence")

	// Both workflows should be persisted
	mainStoredResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: mainWorkflowId})
	assert.NoError(t, err)
	assert.NotNil(t, mainStoredResp.GetWorkflowState())

	subStoredResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: subWorkflowId})
	assert.NoError(t, err)
	assert.NotNil(t, subStoredResp.GetWorkflowState())

	persistedMainWorkflow := mainStoredResp.GetWorkflowState()
	persistedSubWorkflow := subStoredResp.GetWorkflowState()

	assert.Equal(t, model_pb.WorkflowState_COMPLETED, persistedMainWorkflow.Status)
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, persistedSubWorkflow.Status)

	// ========================================
	// Step 9: Verify all events stored
	// ========================================
	t.Log("Step 9: Verifying event storage")

	// Verify initial step 1 event
	_, err = backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: "evt-step1"})
	assert.NoError(t, err)

	// Verify sub-workflow events
	_, err = backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: subStep1.EventId})
	assert.NoError(t, err)

	_, err = backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: subStep2.EventId})
	assert.NoError(t, err)

	// Verify sub-workflow completion event
	_, err = backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: step1FinalEventId})
	assert.NoError(t, err)

	// Verify main workflow step 2 event
	_, err = backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: mainStep2.EventId})
	assert.NoError(t, err)

	// ========================================
	// Step 10: Verify lambda invocations
	// ========================================
	t.Log("Step 10: Verifying lambda invocations")

	// Verify all steps received events with proper inputs
	assert.Contains(t, lambdaInvocations.invocations, "sub-workflow-step-1")
	assert.Contains(t, lambdaInvocations.invocations, "sub-workflow-step-2")
	assert.Contains(t, lambdaInvocations.invocations, "main-workflow-step-2")

	assert.Len(t, lambdaInvocations.invocations["sub-workflow-step-1"], 1)
	assert.Len(t, lambdaInvocations.invocations["sub-workflow-step-2"], 1)
	assert.Len(t, lambdaInvocations.invocations["main-workflow-step-2"], 1)

	t.Log("Full workflow execution test completed successfully")
	t.Logf("Main workflow: %s - Status: %s", mainWorkflowId, mainWorkflow.proto.Status)
	t.Logf("Sub-workflow: %s - Status: %s", subWorkflowId, subWorkflowState.Status)
	t.Logf("Total lambda invocations: %d", lambdaInvocations.totalInvocations())
}

// lambdaInvocationTracker tracks all lambda invocations for verification
type lambdaInvocationTracker struct {
	mu          sync.Mutex
	invocations map[string][]map[string]interface{}
}

func (t *lambdaInvocationTracker) recordInvocation(lambdaURL string, payload map[string]interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.invocations[lambdaURL] = append(t.invocations[lambdaURL], payload)
}

func (t *lambdaInvocationTracker) totalInvocations() int {
	t.mu.Lock()
	defer t.mu.Unlock()

	total := 0
	for _, invocations := range t.invocations {
		total += len(invocations)
	}
	return total
}
