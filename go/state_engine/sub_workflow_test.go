// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"testing"
	"time"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

// Tests for getOrCreateWorkflow

func TestGetOrCreateWorkflow_WithWorkflowCfgId(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	// Create parent workflow state
	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create event state with workflow_cfg_id
	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		WorkflowCfgId: "1000",
	}

	// Call getOrCreateWorkflow
	subWorkflowId, err := parentState.getOrCreateWorkflow(eventState.GetWorkflowCfgId(), eventState)
	assert.NoError(t, err)
	assert.NotEmpty(t, subWorkflowId)
	assert.NotEqual(t, parentWorkflowId, subWorkflowId)

	// Verify sub-workflow was created and persisted
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())
	assert.Equal(t, "1000", subWorkflowState.GetWorkflowCfgId())
	entryStep, entryExists := subWorkflowState.Steps[0]
	assert.True(t, entryExists)
	assert.Equal(t, model_pb.StepState_COMPLETED, entryStep.Status)
	assert.Equal(t, "evt-1", entryStep.EventId)
}

func TestGetOrCreateWorkflow_TriggersEntryStep(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentState.proto.GetWorkflowId(),
		StepId:        1,
		WorkflowCfgId: "1000",
	}

	subWorkflowId, err := parentState.getOrCreateWorkflow(eventState.GetWorkflowCfgId(), eventState)
	require.NoError(t, err)
	require.NotEmpty(t, subWorkflowId)

	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	require.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	require.NotNil(t, subWorkflowState)

	entryStep, entryExists := subWorkflowState.Steps[0]
	assert.True(t, entryExists)
	assert.Equal(t, model_pb.StepState_COMPLETED, entryStep.Status)
	assert.Equal(t, "evt-1", entryStep.EventId)
}

func TestGetOrCreateWorkflow_NoWorkflow(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	// Create event state without workflow field
	eventState := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: parentState.proto.GetWorkflowId(),
		StepId:     1,
		// No workflow field set
	}

	// Call getOrCreateWorkflow with empty workflow_cfg_id
	subWorkflowId, err := parentState.getOrCreateWorkflow("", eventState)
	assert.NoError(t, err)
	assert.Empty(t, subWorkflowId) // Should return empty string
}

func TestGetOrCreateWorkflow_NilEventState(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	// Call with nil event state
	subWorkflowId, err := parentState.getOrCreateWorkflow("1000", nil)
	assert.Error(t, err)
	assert.Empty(t, subWorkflowId)
	assert.Contains(t, err.Error(), "eventState is required")
}

func TestGetOrCreateWorkflow_ConfigNotFound(t *testing.T) {
	wf := loadTestWorkflow(t)

	// Empty configuration store - no configs
	backend := newTestBackend(t)
	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	// Create event state with non-existent workflow_cfg_id
	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentState.proto.GetWorkflowId(),
		StepId:        1,
		WorkflowCfgId: "non-existent",
	}

	// Call getOrCreateWorkflow
	subWorkflowId, err := parentState.getOrCreateWorkflow(eventState.GetWorkflowCfgId(), eventState)
	assert.Error(t, err)
	assert.Empty(t, subWorkflowId)
	assert.Contains(t, err.Error(), "workflow configuration not found")
}

// Tests for HandleEventStateUpdate with workflow field

func TestHandleEventStateUpdate_WithWorkflow(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Create step 1 in EVENT_IN_PROGRESS state
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  baseTime,
	}
	parentState.proto.Steps[1] = stepState

	// Create event state with workflow field
	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		Mtime:         baseTime + 100,
		WorkflowCfgId: "1000",
	}

	// Handle event state update
	err := parentState.HandleEventStateUpdate(eventState)
	assert.NoError(t, err)

	// Verify step state was updated correctly
	updatedStepState := parentState.proto.Steps[1]
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, updatedStepState.Status)
	assert.NotEmpty(t, updatedStepState.WorkflowId)
	assert.Equal(t, "evt-1", updatedStepState.EventId)
	// Parent workflow should be IN_PROGRESS
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, parentState.proto.Status)

	// Verify sub-workflow was created
	subWorkflowId := updatedStepState.WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())
	// Sub-workflow should be IN_PROGRESS after processing entry step (next steps were triggered but not completed)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, subWorkflowState.Status)
	entryStep, entryExists := subWorkflowState.Steps[0]
	assert.True(t, entryExists)
	assert.Equal(t, model_pb.StepState_COMPLETED, entryStep.Status)
	assert.Equal(t, "evt-1", entryStep.EventId)
}

func TestHandleEventStateUpdate_WithWorkflow_StepNotInProgress(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Create step 1 in PENDING_INPUTS state (not in progress)
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_PENDING_INPUTS,
		Mtime:  baseTime,
	}
	parentState.proto.Steps[1] = stepState

	// Create event state with workflow field
	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		Mtime:         baseTime + 100,
		WorkflowCfgId: "1000",
	}

	// Handle event state update - should fail
	err := parentState.HandleEventStateUpdate(eventState)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not in progress")
}

func TestHandleEventStateUpdate_WorkflowCompletion_FullLifecycle(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	// Create parent workflow state
	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()
	baseTime := int64(1000)

	// === PHASE 1: Step 1 starts in EVENT_IN_PROGRESS ===
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  baseTime,
	}
	parentState.proto.Steps[1] = stepState

	// === PHASE 2: Trigger sub-workflow ===
	eventStateWithWorkflow := &model_pb.EventState{
		EventId:       "evt-trigger-workflow",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		Mtime:         baseTime + 100,
		WorkflowCfgId: "1000",
	}

	err := parentState.HandleEventStateUpdate(eventStateWithWorkflow)
	assert.NoError(t, err)

	// Verify step transitioned to WORKFLOW_IN_PROGRESS
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, parentState.proto.Steps[1].Status)
	assert.NotEmpty(t, parentState.proto.Steps[1].WorkflowId)
	subWorkflowId := parentState.proto.Steps[1].WorkflowId

	// Verify sub-workflow was created
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())

	// === PHASE 3: Sub-workflow completes ===
	// Simulate sub-workflow completion by sending completion event without workflow field
	eventStateCompletion := &model_pb.EventState{
		EventId:    "evt-workflow-completed",
		WorkflowId: parentWorkflowId,
		StepId:     1,
		Mtime:      baseTime + 200,
		// No workflow field - this indicates the sub-workflow has completed
	}

	err = parentState.HandleEventStateUpdate(eventStateCompletion)
	assert.NoError(t, err)

	// === PHASE 4: Verify step completed and next steps triggered ===
	// Verify step 1 is now COMPLETED
	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status)
	assert.Equal(t, "evt-workflow-completed", parentState.proto.Steps[1].EventId)

	// Verify step 2 was created (step 2 has step 1 as input according to test workflow)
	step2State, exists := parentState.proto.Steps[2]
	assert.True(t, exists)
	assert.NotNil(t, step2State)
	// Step 2 should have been enqueued as next step
	assert.NotEmpty(t, step2State.EventId)
}

func TestHandleEventStateUpdate_WorkflowInProgress_CannotRetriggerWorkflow(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Create step 1 already in WORKFLOW_IN_PROGRESS state
	stepState := &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "existing-sub-workflow-id",
		Mtime:      baseTime,
	}
	parentState.proto.Steps[1] = stepState

	// Try to trigger another workflow (should be ignored and step should complete)
	eventStateWithWorkflow := &model_pb.EventState{
		EventId:       "evt-another-workflow",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		Mtime:         baseTime + 100,
		WorkflowCfgId: "1000",
	}

	err := parentState.HandleEventStateUpdate(eventStateWithWorkflow)
	assert.NoError(t, err)

	// Verify the workflow field was ignored (because step was in WORKFLOW_IN_PROGRESS)
	// and the step completed normally
	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status)
	// Workflow ID should remain the original one (not changed)
	assert.Equal(t, "existing-sub-workflow-id", parentState.proto.Steps[1].WorkflowId)
}

// Tests for HandleSubWorkflowStateUpdate

func TestHandleSubWorkflowStateUpdate_Success(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	// Create parent workflow
	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create parent step in WORKFLOW_IN_PROGRESS state
	baseTime := int64(1000)
	parentStepState := &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "sub-workflow-123",
		Mtime:      baseTime,
	}
	parentState.proto.Steps[1] = parentStepState

	// Create sub-workflow state with completed result steps
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-123",
		ParentWorkflowId: parentWorkflowId,
		WorkflowCfgId:    "1000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId: 1,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  baseTime + 100,
			},
			2: {
				StepId: 2,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  baseTime + 200,
			},
		},
		Ctime: baseTime,
		Mtime: baseTime + 200,
	}

	// Store sub-workflow
	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	// Set parent workflow to IN_PROGRESS first
	parentState.proto.Status = model_pb.WorkflowState_IN_PROGRESS

	// Handle sub-workflow completion
	err := parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.NoError(t, err)

	// Verify parent step is now completed
	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status)

	// Verify next step (step 2) was triggered
	step2State, exists := parentState.proto.Steps[2]
	assert.True(t, exists)
	assert.NotNil(t, step2State)
	assert.NotEmpty(t, step2State.EventId)

	// Parent workflow should still be IN_PROGRESS because step 2 was just triggered
	// but not completed yet (both steps 1 and 2 are result steps)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, parentState.proto.Status)
}

func TestHandleSubWorkflowStateUpdate_EmptySubWorkflowId(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	// Test with nil state
	err := parentState.HandleSubWorkflowStateUpdate(nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "sub-workflow state is required")

	// Test with state that has empty workflow ID
	emptyState := &model_pb.WorkflowState{
		WorkflowId: "",
	}
	err = parentState.HandleSubWorkflowStateUpdate(emptyState)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "sub-workflow id is required")
}

func TestHandleSubWorkflowStateUpdate_WrongParent(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)

	// Create sub-workflow with different parent
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-123",
		ParentWorkflowId: "different-parent-id",
		WorkflowCfgId:    "1000",
		Steps:            map[uint32]*model_pb.StepState{},
		Ctime:            1000,
		Mtime:            1000,
	}

	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	err := parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "does not belong to parent workflow")
}

func TestHandleSubWorkflowStateUpdate_ResultStepsNotCompleted(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create parent step in WORKFLOW_IN_PROGRESS state
	parentStepState := &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "sub-workflow-123",
		Mtime:      1000,
	}
	parentState.proto.Steps[1] = parentStepState

	// Create sub-workflow with incomplete result steps
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-123",
		ParentWorkflowId: parentWorkflowId,
		WorkflowCfgId:    "1000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId: 1,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1100,
			},
			2: {
				StepId: 2,
				Status: model_pb.StepState_EVENT_IN_PROGRESS, // Not completed yet!
				Mtime:  1100,
			},
		},
		Ctime: 1000,
		Mtime: 1100,
	}

	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	// Should return nil (no error, but not ready)
	err := parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.NoError(t, err)

	// Parent step should still be in WORKFLOW_IN_PROGRESS
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, parentState.proto.Steps[1].Status)
}

func TestHandleSubWorkflowStateUpdate_ParentStepNotFound(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Don't create any parent step that references the sub-workflow

	// Create completed sub-workflow
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-123",
		ParentWorkflowId: parentWorkflowId,
		WorkflowCfgId:    "1000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId: 1,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1100,
			},
			2: {
				StepId: 2,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1200,
			},
		},
		Ctime: 1000,
		Mtime: 1200,
	}

	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	err := parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "parent step for sub-workflow")
	assert.Contains(t, err.Error(), "not found")
}

func TestHandleSubWorkflowStateUpdate_WithExplicitResultSteps(t *testing.T) {
	// Test with a workflow that has explicit result_step_ids
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)

	// Create a workflow config with explicit result steps
	workflowWithResultSteps := &model_pb.Workflow{
		Id:          "2000",
		Name:        "workflow_with_results",
		Description: "Workflow with explicit result steps",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda1"},
								},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "step2",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda2"},
								},
							},
						},
					},
				},
			},
			{
				Id:     3,
				Name:   "step3",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda3"},
								},
							},
						},
					},
				},
			},
		},
		ResultStepIds: []uint32{2, 3}, // Both step 2 and 3 are result steps
	}

	backend := newTestBackend(t)

	// Store configs
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: loadTestWorkflowProto(t),
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowWithResultSteps,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create parent step
	parentStepState := &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "sub-workflow-456",
		Mtime:      1000,
	}
	parentState.proto.Steps[1] = parentStepState

	// Create sub-workflow with both result steps completed
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-456",
		ParentWorkflowId: parentWorkflowId,
		WorkflowCfgId:    "2000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId: 1,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1100,
			},
			2: {
				StepId: 2,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1200,
			},
			3: {
				StepId: 3,
				Status: model_pb.StepState_COMPLETED,
				Mtime:  1200,
			},
		},
		Ctime: 1000,
		Mtime: 1200,
	}

	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	// Handle sub-workflow completion
	err := parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.NoError(t, err)

	// Verify parent step completed
	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status)
}

func TestHandleSubWorkflowStateUpdate_ParentStepEventContainsSubWorkflowResults(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)

	// Create a workflow configuration with explicit result steps (1 and 2)
	subWorkflowProto := loadTestWorkflowProto(t)
	subWorkflowProto.ResultStepIds = []uint32{1, 2} // Both steps are result steps

	backend := newTestBackend(t)

	// Store config
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: subWorkflowProto,
	})

	params := backend.clientParams()

	parentState := NewWorkflowState(wf, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create parent step in WORKFLOW_IN_PROGRESS state
	baseTime := int64(1000)
	parentStepState := &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "sub-workflow-123",
		Mtime:      baseTime,
	}
	parentState.proto.Steps[1] = parentStepState

	// Store events for sub-workflow result steps
	event1PayloadStruct, _ := structpb.NewStruct(map[string]interface{}{"result": "step1_output"})
	event1 := &model_pb.Event{
		EventId: "sub-evt-1",
		Event:   event1PayloadStruct,
		Ctime:   uint64(baseTime),
	}
	_, err := backend.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: event1})
	require.NoError(t, err)

	event2PayloadStruct, _ := structpb.NewStruct(map[string]interface{}{"result": "step2_output"})
	event2 := &model_pb.Event{
		EventId: "sub-evt-2",
		Event:   event2PayloadStruct,
		Ctime:   uint64(baseTime + 100),
	}
	_, err = backend.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: event2})
	require.NoError(t, err)

	// Create sub-workflow state with completed result steps
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-123",
		ParentWorkflowId: parentWorkflowId,
		WorkflowCfgId:    "1000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId:  1,
				Status:  model_pb.StepState_COMPLETED,
				EventId: "sub-evt-1",
				Mtime:   baseTime + 100,
			},
			2: {
				StepId:  2,
				Status:  model_pb.StepState_COMPLETED,
				EventId: "sub-evt-2",
				Mtime:   baseTime + 200,
			},
		},
		Ctime: baseTime,
		Mtime: baseTime + 200,
	}

	// Store sub-workflow
	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	// Set parent workflow to IN_PROGRESS first
	parentState.proto.Status = model_pb.WorkflowState_IN_PROGRESS

	// Handle sub-workflow completion
	err = parentState.HandleSubWorkflowStateUpdate(subWorkflowState)
	assert.NoError(t, err)

	// Verify parent step is now completed
	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status)

	// Verify parent step has an event_id set
	parentEventId := parentState.proto.Steps[1].EventId
	assert.NotEmpty(t, parentEventId, "parent step should have event_id set")

	// Retrieve the parent step's event
	parentEventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: parentEventId})
	assert.NoError(t, err)
	parentEvent := parentEventResp.GetEvent()
	assert.NotNil(t, parentEvent)

	// Parse the event payload
	payload := parentEvent.Event.AsMap()

	// Verify the payload contains sub_workflow_id
	assert.Equal(t, "sub-workflow-123", payload["sub_workflow_id"])

	// Verify the payload contains outputs with both result steps
	// outputs now contain event IDs instead of event payloads
	resultOutputs, ok := payload["outputs"].(map[string]interface{})
	assert.True(t, ok, "outputs should be a map")
	assert.Contains(t, resultOutputs, "validate_input")
	assert.Contains(t, resultOutputs, "charge_bill")

	// Verify the result step outputs are event IDs
	validateInputEventId, ok := resultOutputs["validate_input"].(string)
	assert.True(t, ok, "validate_input should be an event ID string")
	assert.Equal(t, "sub-evt-1", validateInputEventId)

	chargeBillEventId, ok := resultOutputs["charge_bill"].(string)
	assert.True(t, ok, "charge_bill should be an event ID string")
	assert.Equal(t, "sub-evt-2", chargeBillEventId)
}

// Tests for static sub-workflow configuration in Step

func TestStaticSubWorkflow_StepWithWorkflowCfgId(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create a sub-workflow configuration
	subWorkflowProto := &model_pb.Workflow{
		Id:   "sub-workflow-1000",
		Name: "sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "sub_step_1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub-lambda"}},
							},
						},
					},
				},
			},
		},
	}

	// Create a parent workflow with a step that has static workflow_cfg_id
	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-2000",
		Name: "parent_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step_with_static_subworkflow",
				Inputs: []uint32{0},
				SubWorkflow: &model_pb.Step_WorkflowCfgId{
					WorkflowCfgId: "sub-workflow-1000", // Static sub-workflow reference
				},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/parent-lambda"}},
							},
						},
					},
				},
			},
		},
	}

	backend := newTestBackend(t)

	// Store both workflow configurations
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: subWorkflowProto,
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowProto,
	})

	// Create parent workflow config
	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	params := backend.clientParams()

	parentState := NewWorkflowState(parentWorkflowCfg, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create step 1 in EVENT_IN_PROGRESS state
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  1000,
	}
	parentState.proto.Steps[1] = stepState

	// Create event state WITHOUT workflow_cfg_id (lambda didn't return a sub-workflow)
	// The static sub-workflow from step config should be used
	eventState := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: parentWorkflowId,
		StepId:     1,
		Mtime:      1100,
		// No WorkflowCfgId - should fall back to step's static config
	}

	// Handle event state update
	err = parentState.HandleEventStateUpdate(eventState)
	assert.NoError(t, err)

	// Verify step state was updated to WORKFLOW_IN_PROGRESS (sub-workflow triggered)
	updatedStepState := parentState.proto.Steps[1]
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, updatedStepState.Status)
	assert.NotEmpty(t, updatedStepState.WorkflowId, "Sub-workflow should have been created")

	// Verify sub-workflow was created with correct config
	subWorkflowId := updatedStepState.WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())
	assert.Equal(t, "sub-workflow-1000", subWorkflowState.GetWorkflowCfgId())
}

func TestStaticSubWorkflow_LambdaTakesPrecedence(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create two different sub-workflow configurations
	staticSubWorkflowProto := &model_pb.Workflow{
		Id:   "static-sub-workflow",
		Name: "static_sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "static_sub_step",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/static-sub"}},
							},
						},
					},
				},
			},
		},
	}

	lambdaSubWorkflowProto := &model_pb.Workflow{
		Id:   "lambda-sub-workflow",
		Name: "lambda_sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "lambda_sub_step",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/lambda-sub"}},
							},
						},
					},
				},
			},
		},
	}

	// Create parent workflow with static sub-workflow reference
	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-3000",
		Name: "parent_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step_with_both",
				Inputs: []uint32{0},
				SubWorkflow: &model_pb.Step_WorkflowCfgId{
					WorkflowCfgId: "static-sub-workflow", // Static reference
				},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/parent"}},
							},
						},
					},
				},
			},
		},
	}

	backend := newTestBackend(t)

	// Store all workflow configurations
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: staticSubWorkflowProto,
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: lambdaSubWorkflowProto,
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowProto,
	})

	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	params := backend.clientParams()

	parentState := NewWorkflowState(parentWorkflowCfg, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Create step 1 in EVENT_IN_PROGRESS state
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  1000,
	}
	parentState.proto.Steps[1] = stepState

	// Create event state WITH workflow_cfg_id from lambda (should take precedence)
	eventState := &model_pb.EventState{
		EventId:       "evt-1",
		WorkflowId:    parentWorkflowId,
		StepId:        1,
		Mtime:         1100,
		WorkflowCfgId: "lambda-sub-workflow", // Lambda-provided config should take precedence
	}

	// Handle event state update
	err = parentState.HandleEventStateUpdate(eventState)
	assert.NoError(t, err)

	// Verify step state was updated to WORKFLOW_IN_PROGRESS
	updatedStepState := parentState.proto.Steps[1]
	assert.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, updatedStepState.Status)

	// Verify sub-workflow was created with LAMBDA config (not static)
	subWorkflowId := updatedStepState.WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, "lambda-sub-workflow", subWorkflowState.GetWorkflowCfgId(), "Lambda config should take precedence over static config")
}

// Tests for processor-less steps with sub_workflow

func TestProcessorlessStep_WithWorkflowCfgId(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create a sub-workflow configuration
	subWorkflowProto := &model_pb.Workflow{
		Id:   "sub-workflow-for-processorless",
		Name: "sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "sub_step_1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub-lambda"}},
							},
						},
					},
				},
			},
		},
	}

	// Create a parent workflow with a processor-less step that has workflow_cfg_id
	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-processorless",
		Name: "parent_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "processorless_step",
				Inputs: []uint32{0},
				// No ProcessorRef - processor-less step
				SubWorkflow: &model_pb.Step_WorkflowCfgId{
					WorkflowCfgId: "sub-workflow-for-processorless",
				},
			},
		},
	}

	backend := newTestBackend(t)

	// Store both workflow configurations
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: subWorkflowProto,
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowProto,
	})

	// Create parent workflow config
	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	// Verify the step has no processor
	step, err := parentWorkflowCfg.StepById(1)
	require.NoError(t, err)
	assert.False(t, step.HasProcessor(), "Step should not have a processor")
	assert.True(t, step.HasSubWorkflow(), "Step should have a sub_workflow")

	params := backend.clientParams()

	parentState := NewWorkflowState(parentWorkflowCfg, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Persist the parent workflow state
	err = parentState.PersistState(false)
	require.NoError(t, err)

	// To start the workflow, we need to set entry step to EVENT_IN_PROGRESS and then call HandleEventStateUpdate
	entryStepState := parentState.proto.Steps[EntryStepId]
	entryStepState.Status = model_pb.StepState_EVENT_IN_PROGRESS

	entryEventState := &model_pb.EventState{
		EventId:    entryStepState.EventId,
		WorkflowId: parentWorkflowId,
		StepId:     EntryStepId,
		Mtime:      1000,
	}

	// Handle the entry step event - this should complete entry step and activate step 1 (the processor-less step)
	err = parentState.HandleEventStateUpdate(entryEventState)
	require.NoError(t, err)

	// Wait for async processing to complete - processor-less step should directly trigger sub-workflow
	require.Eventually(t, func() bool {
		stepState, exists := parentState.proto.Steps[1]
		return exists && stepState.Status == model_pb.StepState_WORKFLOW_IN_PROGRESS && stepState.WorkflowId != ""
	}, 2*time.Second, 50*time.Millisecond, "Step 1 should transition to WORKFLOW_IN_PROGRESS with sub-workflow")

	// Verify sub-workflow was created
	subWorkflowId := parentState.proto.Steps[1].WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())
	assert.Equal(t, "sub-workflow-for-processorless", subWorkflowState.GetWorkflowCfgId())
}

func TestProcessorlessStep_WithInlineWorkflowCfg(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create a parent workflow with a processor-less step that has inline workflow_cfg
	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-inline-cfg",
		Name: "parent_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "processorless_step_inline",
				Inputs: []uint32{0},
				// No ProcessorRef - processor-less step
				SubWorkflow: &model_pb.Step_WorkflowCfg{
					WorkflowCfg: &model_pb.Workflow{
						Name: "inline_sub_workflow",
						Steps: []*model_pb.Step{
							{
								Id:     1,
								Name:   "inline_sub_step",
								Inputs: []uint32{0},
								ProcessorRef: &model_pb.Step_Processor{
									Processor: &model_pb.Processor{
										Type: &model_pb.Processor_Http{
											Http: &model_pb.HttpProcessor{
												Lambdas: []*model_pb.Lambda{{Url: "http://example.com/inline-sub-lambda"}},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	backend := newTestBackend(t)

	// Store parent workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowProto,
	})

	// Create parent workflow config
	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	// Verify the step has no processor but has sub_workflow
	step, err := parentWorkflowCfg.StepById(1)
	require.NoError(t, err)
	assert.False(t, step.HasProcessor(), "Step should not have a processor")
	assert.True(t, step.HasSubWorkflow(), "Step should have a sub_workflow")

	params := backend.clientParams()

	parentState := NewWorkflowState(parentWorkflowCfg, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Persist the parent workflow state
	err = parentState.PersistState(false)
	require.NoError(t, err)

	// To start the workflow, set entry step to EVENT_IN_PROGRESS and call HandleEventStateUpdate
	entryStepState := parentState.proto.Steps[EntryStepId]
	entryStepState.Status = model_pb.StepState_EVENT_IN_PROGRESS

	entryEventState := &model_pb.EventState{
		EventId:    entryStepState.EventId,
		WorkflowId: parentWorkflowId,
		StepId:     EntryStepId,
		Mtime:      1000,
	}

	err = parentState.HandleEventStateUpdate(entryEventState)
	require.NoError(t, err)

	// Wait for sub-workflow to be triggered
	require.Eventually(t, func() bool {
		stepState, exists := parentState.proto.Steps[1]
		return exists && stepState.Status == model_pb.StepState_WORKFLOW_IN_PROGRESS && stepState.WorkflowId != ""
	}, 2*time.Second, 50*time.Millisecond, "Step 1 should transition to WORKFLOW_IN_PROGRESS with sub-workflow")

	// Verify sub-workflow was created with auto-generated ID
	subWorkflowId := parentState.proto.Steps[1].WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, parentWorkflowId, subWorkflowState.GetParentWorkflowId())

	// The inline config should have been registered with an auto-generated ID
	subWorkflowCfgId := subWorkflowState.GetWorkflowCfgId()
	assert.NotEmpty(t, subWorkflowCfgId, "Sub-workflow should have a config ID")
}

func TestProcessorlessStep_ValidationError_NoSubWorkflow(t *testing.T) {
	// Test that a step without a processor AND without sub_workflow fails validation

	// Create a workflow with a step that has neither processor nor sub_workflow
	workflowProto := &model_pb.Workflow{
		Id:   "invalid-workflow",
		Name: "invalid_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "invalid_step",
				Inputs: []uint32{0},
				// No ProcessorRef
				// No SubWorkflow
			},
		},
	}

	// This should fail validation
	_, err := configs.NewWorkflow(workflowProto)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "processor is required")
	assert.Contains(t, err.Error(), "unless sub_workflow is defined")
}

func TestProcessorlessStep_InputsPassedToSubWorkflow(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create a sub-workflow configuration
	subWorkflowProto := &model_pb.Workflow{
		Id:   "sub-workflow-inputs-test",
		Name: "sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "sub_step_1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub-lambda"}},
							},
						},
					},
				},
			},
		},
	}

	// Create a parent workflow with:
	// - Step 1: has processor, produces output
	// - Step 2: processor-less, takes step 1 as input, triggers sub-workflow
	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-inputs-test",
		Name: "parent_workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "producer_step",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/producer"}},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "processorless_consumer",
				Inputs: []uint32{1}, // Takes step 1 as input
				// No ProcessorRef
				SubWorkflow: &model_pb.Step_WorkflowCfgId{
					WorkflowCfgId: "sub-workflow-inputs-test",
				},
			},
		},
		ResultStepIds: []uint32{2},
	}

	backend := newTestBackend(t)

	// Store workflow configurations
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: subWorkflowProto,
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: parentWorkflowProto,
	})

	// Create parent workflow config
	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	params := backend.clientParams()

	parentState := NewWorkflowState(parentWorkflowCfg, params)
	parentWorkflowId := parentState.proto.GetWorkflowId()

	// Persist the parent workflow state
	err = parentState.PersistState(false)
	require.NoError(t, err)

	// Simulate step 1 completing with an output event
	step1EventPayloadStruct, _ := structpb.NewStruct(map[string]interface{}{
		"result": "step1_output_data",
	})
	step1Event := &model_pb.Event{
		EventId: "step1-output-event",
		Event:   step1EventPayloadStruct,
		Ctime:   1000,
	}
	_, err = backend.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{Event: step1Event})
	require.NoError(t, err)

	// Set step 1 as EVENT_IN_PROGRESS first (simulating lambda running)
	parentState.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "step1-output-event",
		Mtime:   1000,
	}

	// Complete step 1 by handling the event state update (simulating lambda completion)
	step1EventState := &model_pb.EventState{
		EventId:    "step1-output-event",
		WorkflowId: parentWorkflowId,
		StepId:     1,
		Mtime:      1000,
	}

	err = parentState.HandleEventStateUpdate(step1EventState)
	require.NoError(t, err)

	// Wait for step 2 to be triggered (processor-less step should trigger sub-workflow)
	require.Eventually(t, func() bool {
		stepState, exists := parentState.proto.Steps[2]
		return exists && stepState.Status == model_pb.StepState_WORKFLOW_IN_PROGRESS && stepState.WorkflowId != ""
	}, 2*time.Second, 50*time.Millisecond, "Step 2 should trigger sub-workflow")

	// Verify the event that was created for step 2 exists and has an event ID
	step2EventId := parentState.proto.Steps[2].EventId
	assert.NotEmpty(t, step2EventId, "Step 2 should have an event ID")

	step2EventResp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: step2EventId})
	require.NoError(t, err)
	step2Event := step2EventResp.GetEvent()
	assert.NotNil(t, step2Event)
	assert.NotNil(t, step2Event.Event, "Step 2 event should have payload")

	// Verify sub-workflow was created with correct config
	subWorkflowId := parentState.proto.Steps[2].WorkflowId
	subWorkflowResp, err := backend.workflowStateStore.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: subWorkflowId,
	})
	assert.NoError(t, err)
	subWorkflowState := subWorkflowResp.GetWorkflowState()
	assert.NotNil(t, subWorkflowState)
	assert.Equal(t, "sub-workflow-inputs-test", subWorkflowState.GetWorkflowCfgId())
}

// A sub-workflow's entry event is the parent step's output event: they share
// an id on purpose, and the parent's payload is the data the sub-workflow was
// started with. Synthesizing an entry payload over the top of it erased that,
// and every backend's StoreEvent upserts by id, so the loss was silent.
func TestGetOrCreateWorkflow_EntryEventKeepsParentStepOutput(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	subWorkflowProto := &model_pb.Workflow{
		Id:   "sub-workflow-payload",
		Name: "sub_workflow_payload",
		Steps: []*model_pb.Step{{
			Id:     1,
			Name:   "sub_step_1",
			Inputs: []uint32{0},
			ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
					Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub-lambda"}},
				}},
			}},
		}},
	}

	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-payload",
		Name: "parent_workflow_payload",
		Steps: []*model_pb.Step{{
			Id:          1,
			Name:        "step_with_subworkflow",
			Inputs:      []uint32{0},
			SubWorkflow: &model_pb.Step_WorkflowCfgId{WorkflowCfgId: "sub-workflow-payload"},
			ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
					Lambdas: []*model_pb.Lambda{{Url: "http://example.com/parent-lambda"}},
				}},
			}},
		}},
	}

	backend := newTestBackend(t)
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: subWorkflowProto})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: parentWorkflowProto})

	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	parentState := NewWorkflowState(parentWorkflowCfg, backend.clientParams())
	parentState.proto.Steps[1] = &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  1000,
	}

	// The parent step's output: what the sub-workflow is supposed to act on.
	outputPayload, err := structpb.NewStruct(map[string]interface{}{
		"post_id":      "po-1",
		"posted_state": "POSTED",
	})
	require.NoError(t, err)
	_, err = backend.eventStore.StoreEvent(ctx, &services_pb.StoreEventRequest{
		Event: &model_pb.Event{EventId: "evt-parent-output", Event: outputPayload},
	})
	require.NoError(t, err)

	require.NoError(t, parentState.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-parent-output",
		WorkflowId: parentState.proto.GetWorkflowId(),
		StepId:     1,
		Mtime:      1100,
	}))

	require.Equal(t, model_pb.StepState_WORKFLOW_IN_PROGRESS, parentState.proto.Steps[1].Status)
	require.NotEmpty(t, parentState.proto.Steps[1].WorkflowId, "sub-workflow should have been created")

	// The entry event the sub-workflow will read must still be the parent's output.
	resp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: "evt-parent-output"})
	require.NoError(t, err)
	fields := resp.GetEvent().GetEvent().GetFields()

	assert.Equal(t, "po-1", fields["post_id"].GetStringValue(),
		"the sub-workflow's entry lost the parent step's payload")
	assert.Equal(t, "POSTED", fields["posted_state"].GetStringValue())
	assert.NotContains(t, fields, "parent_event_id",
		"the synthetic entry payload overwrote a real output event")
}

// With no output event to inherit, an entry event is still synthesized, so a
// processor-less parent step keeps working.
func TestGetOrCreateWorkflow_EntryEventSynthesizedWhenAbsent(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	subWorkflowProto := &model_pb.Workflow{
		Id:   "sub-workflow-absent",
		Name: "sub_workflow_absent",
		Steps: []*model_pb.Step{{
			Id:     1,
			Name:   "sub_step_1",
			Inputs: []uint32{0},
			ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
					Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub-lambda"}},
				}},
			}},
		}},
	}

	parentWorkflowProto := &model_pb.Workflow{
		Id:   "parent-workflow-absent",
		Name: "parent_workflow_absent",
		Steps: []*model_pb.Step{{
			Id:          1,
			Name:        "step_with_subworkflow",
			Inputs:      []uint32{0},
			SubWorkflow: &model_pb.Step_WorkflowCfgId{WorkflowCfgId: "sub-workflow-absent"},
			ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
					Lambdas: []*model_pb.Lambda{{Url: "http://example.com/parent-lambda"}},
				}},
			}},
		}},
	}

	backend := newTestBackend(t)
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: subWorkflowProto})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: parentWorkflowProto})

	parentWorkflowCfg, err := configs.NewWorkflow(parentWorkflowProto)
	require.NoError(t, err)

	parentState := NewWorkflowState(parentWorkflowCfg, backend.clientParams())
	parentState.proto.Steps[1] = &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  1000,
	}

	require.NoError(t, parentState.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-no-output",
		WorkflowId: parentState.proto.GetWorkflowId(),
		StepId:     1,
		Mtime:      1100,
	}))

	require.NotEmpty(t, parentState.proto.Steps[1].WorkflowId, "sub-workflow should have been created")

	resp, err := backend.eventStore.GetEvent(ctx, &services_pb.GetEventRequest{EventId: "evt-no-output"})
	require.NoError(t, err)
	fields := resp.GetEvent().GetEvent().GetFields()
	assert.Equal(t, "evt-no-output", fields["parent_event_id"].GetStringValue())
	assert.Contains(t, fields, "workflow_id")
}

// A branching sub-workflow completes exactly one arm; the others are never
// created. A parent that insisted on every result step being COMPLETED waited
// on steps that would never exist, so its own step sat in WORKFLOW_IN_PROGRESS
// forever — even though the sub-workflow had already declared itself COMPLETED.
func TestHandleSubWorkflowStateUpdate_BranchedSubWorkflowCompletesParent(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)

	routes, err := structpb.NewStruct(map[string]interface{}{
		"routes": []interface{}{
			map[string]interface{}{"name": "A"},
			map[string]interface{}{"name": "B"},
		},
	})
	require.NoError(t, err)

	httpProc := func(url string) *model_pb.Processor {
		return &model_pb.Processor{
			Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{{Url: url}},
			}},
		}
	}
	router := httpProc("http://localhost:8080/route")
	router.ConfigurationValues = routes

	branched := &model_pb.Workflow{
		Id:   "3000",
		Name: "branched_sub_workflow",
		Steps: []*model_pb.Step{
			{
				Id:           1,
				Name:         "route",
				Inputs:       []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{Processor: router},
			},
			{
				Id:           2,
				Name:         "arm_a",
				Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"A"}}},
				ProcessorRef: &model_pb.Step_Processor{Processor: httpProc("http://localhost:8080/a")},
			},
			{
				Id:           3,
				Name:         "arm_b",
				Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"B"}}},
				ProcessorRef: &model_pb.Step_Processor{Processor: httpProc("http://localhost:8080/b")},
			},
		},
		ResultStepIds: []uint32{2, 3}, // one per arm; only one can ever complete
	}

	backend := newTestBackend(t)
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: loadTestWorkflowProto(t),
	})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: branched,
	})

	parentState := NewWorkflowState(wf, backend.clientParams())
	parentState.proto.Steps[1] = &model_pb.StepState{
		StepId:     1,
		Status:     model_pb.StepState_WORKFLOW_IN_PROGRESS,
		WorkflowId: "sub-workflow-branched",
		Mtime:      1000,
	}

	// Branch A was taken: step 2 ran, step 3 has no state at all.
	subWorkflowState := &model_pb.WorkflowState{
		WorkflowId:       "sub-workflow-branched",
		ParentWorkflowId: parentState.proto.GetWorkflowId(),
		WorkflowCfgId:    "3000",
		Steps: map[uint32]*model_pb.StepState{
			1: {StepId: 1, Status: model_pb.StepState_COMPLETED, Mtime: 1100, SelectedNextStepId: 2},
			2: {StepId: 2, Status: model_pb.StepState_COMPLETED, Mtime: 1200},
		},
		Ctime: 1000,
		Mtime: 1200,
	}
	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: subWorkflowState,
	})

	require.NoError(t, parentState.HandleSubWorkflowStateUpdate(subWorkflowState))

	assert.Equal(t, model_pb.StepState_COMPLETED, parentState.proto.Steps[1].Status,
		"parent step never completed: the unselected arm's result step blocked it forever")
}
