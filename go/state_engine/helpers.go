// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"fmt"
	"sort"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// IsWorkflowCompleted checks if all result steps in the workflow have completed.
// Returns true if all result steps (or all terminal steps if no explicit result steps) are completed.
//
// Parameters:
//   - workflowCfg: The workflow configuration
//   - workflowState: The workflow state to check
//
// Returns:
//   - true if all result steps are completed, false otherwise
func IsWorkflowCompleted(workflowCfg *configs.Workflow, workflowState *model_pb.WorkflowState) bool {
	if workflowCfg == nil || workflowState == nil {
		return false
	}

	// Get result step IDs from workflow configuration
	resultStepIds := workflowCfg.ResultStepIds()

	// If there are no result steps defined, the workflow is not considered complete
	// until explicitly set (this is a safety check)
	if len(resultStepIds) == 0 {
		return false
	}

	activeSteps, routesResolved := activeWorkflowSteps(workflowCfg, workflowState)
	if !routesResolved {
		return false
	}

	activeResults := 0
	for _, resultStepId := range resultStepIds {
		if !activeSteps[resultStepId] {
			continue
		}
		activeResults++
		stepState, exists := workflowState.Steps[resultStepId]
		if !exists {
			return false
		}
		if stepState.Status != model_pb.StepState_COMPLETED &&
			stepState.Status != model_pb.StepState_SKIPPED {
			return false
		}
	}

	return activeResults > 0
}

// activeWorkflowSteps evaluates configured branch selections without changing
// the existing ALL-input dependency semantics. It returns false for
// routesResolved while any active branching step has not completed yet.
func activeWorkflowSteps(workflowCfg *configs.Workflow, workflowState *model_pb.WorkflowState) (map[uint32]bool, bool) {
	active := map[uint32]bool{0: true}
	steps := append([]*configs.Step(nil), workflowCfg.Steps...)
	sort.Slice(steps, func(i, j int) bool { return steps[i].Id() < steps[j].Id() })
	routesResolved := true

	for _, step := range steps {
		isActive := true
		for _, inputID := range step.Inputs() {
			if !active[inputID] {
				isActive = false
				break
			}
			dependency := step.DependencyFrom(inputID)
			if dependency != nil && len(dependency.GetBranches()) > 0 {
				inputState := workflowState.Steps[inputID]
				if inputState == nil || inputState.GetStatus() != model_pb.StepState_COMPLETED {
					isActive = false
					break
				}
				if inputState.GetSelectedNextStepId() != step.Id() {
					isActive = false
					break
				}
			}
		}
		active[step.Id()] = isActive
		if isActive && workflowCfg.HasBranchesFrom(step.Id()) {
			state := workflowState.Steps[step.Id()]
			if state == nil || state.GetStatus() != model_pb.StepState_COMPLETED {
				routesResolved = false
			}
		}
	}
	return active, routesResolved
}

// GetWorkflowEventPayload creates an event payload representing workflow completion.
// This helper function gathers event IDs from all result steps and constructs a combined event payload.
//
// This function can be used for any workflow (parent or sub-workflow) to gather its result outputs.
//
// Parameters:
//   - workflowCfg: The workflow configuration
//   - workflowState: The workflow state to construct the payload for
//
// Returns:
//   - A map containing the event payload with workflow_id and outputs
//   - An error if payload construction fails
//
// The returned payload structure (using camelCase for consistency):
//
//	{
//	    "workflowId": <workflow id>,
//	    "outputs": {
//	        "<result_step_name>": <result_step_event_id>,
//	        ...
//	    }
//	}
func GetWorkflowEventPayload(
	workflowCfg *configs.Workflow,
	workflowState *model_pb.WorkflowState,
) (map[string]interface{}, error) {

	if workflowCfg == nil {
		return nil, fmt.Errorf("workflowCfg is required")
	}

	if workflowState == nil {
		return nil, fmt.Errorf("workflowState is required")
	}

	// Get result step IDs from the configuration (handles default to highest step ID)
	resultStepIds := workflowCfg.ResultStepIds()

	activeSteps, routesResolved := activeWorkflowSteps(workflowCfg, workflowState)
	if !routesResolved {
		return nil, fmt.Errorf("workflow has unresolved branch decisions")
	}

	// Gather event IDs from active result steps
	// Note: using map[string]interface{} to support structpb.NewStruct conversion
	resultOutputs := make(map[string]interface{})
	for _, resultStepId := range resultStepIds {
		// Validate every configured result ID even when branch selection makes
		// that result inactive for this particular execution.
		resultStepCfg, err := workflowCfg.StepById(resultStepId)
		if err != nil {
			return nil, fmt.Errorf("failed to get result step %v configuration: %w", resultStepId, err)
		}
		if !activeSteps[resultStepId] {
			continue
		}
		resultStep, exists := workflowState.Steps[resultStepId]
		if !exists {
			return nil, fmt.Errorf("result step %v not found in workflow state", resultStepId)
		}

		// Get the event ID for this result step
		resultEventId := resultStep.GetEventId()
		if resultEventId == "" {
			// Skip result steps without event IDs
			continue
		}

		resultOutputs[resultStepCfg.Name()] = resultEventId
	}

	// Create combined event payload representing workflow completion
	workflowEventPayload := map[string]interface{}{
		"workflowId": workflowState.GetWorkflowId(),
		"outputs":    resultOutputs,
	}

	return workflowEventPayload, nil
}

// GetStepEventPayload creates an event payload for a specific step by gathering input event IDs.
// This helper function gathers event IDs from all input steps for the specified step,
// and constructs a combined event payload.
//
// Parameters:
//   - workflowCfg: The workflow configuration
//   - workflowState: The workflow state containing the step
//   - stepId: The step ID to construct the payload for
//
// Returns:
//   - A map containing the event payload matching WolveflowRequest structure
//   - An error if payload construction fails
//
// The returned payload structure (flat structure matching WolveflowRequest proto):
//
//	{
//	    "workflowId": <workflow id>,
//	    "stepId": <step id>,
//	    "inputs": {
//	        "<input_step_name>": <input_step_event_id>,
//	        ...
//	    }
//	}
func GetStepEventPayload(
	workflowCfg *configs.Workflow,
	workflowState *model_pb.WorkflowState,
	stepId uint32,
) (map[string]interface{}, error) {

	if workflowCfg == nil {
		return nil, fmt.Errorf("workflowCfg is required")
	}

	if workflowState == nil {
		return nil, fmt.Errorf("workflowState is required")
	}

	// Get step configuration to find input steps
	step, err := workflowCfg.StepById(stepId)
	if err != nil {
		return nil, fmt.Errorf("failed to get step configuration for step %v: %w", stepId, err)
	}

	// Gather event IDs from all input steps
	// Note: using map[string]interface{} to support structpb.NewStruct conversion
	inputs := make(map[string]interface{})
	for _, inputStepId := range step.Inputs() {
		// Get the input step state
		inputStepState, exists := workflowState.Steps[inputStepId]
		if !exists {
			if step.MinReadyInputs() > 0 {
				// Quorum fan-in: an input that never activated is simply
				// absent from the payload.
				continue
			}
			return nil, fmt.Errorf("input step %v not found for step %v", inputStepId, stepId)
		}

		// Only COMPLETED inputs carry an output event. An in-flight step's
		// event id is the input event it was dispatched with (relevant for
		// quorum fan-in, which activates before all inputs finish); skipped
		// and failed steps have no output at all.
		if inputStepState.GetStatus() != model_pb.StepState_COMPLETED {
			continue
		}

		// Get the event ID from the input step
		inputEventId := inputStepState.GetEventId()
		if inputEventId == "" {
			// Skip inputs without event IDs
			continue
		}

		// Get the input step name
		inputStep, err := workflowCfg.StepById(inputStepId)
		if err != nil {
			return nil, fmt.Errorf("failed to get step configuration for input step %v: %w", inputStepId, err)
		}

		// Add the event ID to inputs map with step name as key
		inputs[inputStep.Name()] = inputEventId
	}

	// Create flat payload matching WolveflowRequest proto structure
	stepEventPayload := map[string]interface{}{
		"workflowId": workflowState.GetWorkflowId(),
		"stepId":     stepId,
		"inputs":     inputs,
	}

	return stepEventPayload, nil
}

// Placeholder for future helper functions
var _ = model_pb.WorkflowState{}
