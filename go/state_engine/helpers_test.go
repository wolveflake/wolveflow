// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"testing"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Test cases for GetWorkflowEventPayload

func TestGetWorkflowEventPayload_Success(t *testing.T) {
	// Setup test data
	workflowId := "workflow-123"
	configId := "config-456"
	resultStepId1 := uint32(10)
	resultStepId2 := uint32(20)
	eventId1 := "event-1"
	eventId2 := "event-2"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			resultStepId1: {
				StepId:  resultStepId1,
				EventId: eventId1,
				Status:  model_pb.StepState_COMPLETED,
			},
			resultStepId2: {
				StepId:  resultStepId2,
				EventId: eventId2,
				Status:  model_pb.StepState_COMPLETED,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:            configId,
		Name:          "test_workflow",
		ResultStepIds: []uint32{resultStepId1, resultStepId2},
		Steps: []*model_pb.Step{
			{
				Id:   resultStepId1,
				Name: "step_one",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
			{
				Id:   resultStepId2,
				Name: "step_two",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	// Execute function
	payload, err := GetWorkflowEventPayload(workflowCfg, workflowState)

	// Verify results
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if payload == nil {
		t.Fatal("Expected non-nil payload")
	}

	// Check workflowId
	if payload["workflowId"] != workflowId {
		t.Errorf("Expected workflowId %v, got %v", workflowId, payload["workflowId"])
	}

	// Check outputs - should now contain event IDs instead of payloads
	resultOutputs, ok := payload["outputs"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected outputs to be map[string]interface{}")
	}

	if len(resultOutputs) != 2 {
		t.Errorf("Expected 2 result outputs, got %d", len(resultOutputs))
	}

	// Verify step_one output contains event ID
	if stepOneEventId, exists := resultOutputs["step_one"]; !exists {
		t.Error("Expected step_one in outputs")
	} else if stepOneEventId != eventId1 {
		t.Errorf("Expected step_one event ID to be %v, got %v", eventId1, stepOneEventId)
	}

	// Verify step_two output contains event ID
	if stepTwoEventId, exists := resultOutputs["step_two"]; !exists {
		t.Error("Expected step_two in outputs")
	} else if stepTwoEventId != eventId2 {
		t.Errorf("Expected step_two event ID to be %v, got %v", eventId2, stepTwoEventId)
	}
}

func TestGetWorkflowEventPayload_NilWorkflowCfg(t *testing.T) {
	workflowState := &model_pb.WorkflowState{
		WorkflowId: "workflow-123",
	}

	payload, err := GetWorkflowEventPayload(nil, workflowState)

	if err == nil {
		t.Fatal("Expected error for nil workflowCfg")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	if err.Error() != "workflowCfg is required" {
		t.Errorf("Expected 'workflowCfg is required' error, got: %v", err)
	}
}

func TestGetWorkflowEventPayload_NilWorkflowState(t *testing.T) {
	workflowCfg := &configs.Workflow{}

	payload, err := GetWorkflowEventPayload(workflowCfg, nil)

	if err == nil {
		t.Fatal("Expected error for nil workflowState")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	if err.Error() != "workflowState is required" {
		t.Errorf("Expected 'workflowState is required' error, got: %v", err)
	}
}

func TestGetWorkflowEventPayload_ResultStepNotFoundInState(t *testing.T) {
	workflowId := "workflow-123"
	configId := "config-456"
	resultStepId := uint32(10)

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps:         map[uint32]*model_pb.StepState{}, // Empty steps
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:            configId,
		Name:          "test_workflow",
		ResultStepIds: []uint32{resultStepId},
		Steps: []*model_pb.Step{
			{
				Id:   resultStepId,
				Name: "result_step",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetWorkflowEventPayload(workflowCfg, workflowState)

	if err == nil {
		t.Fatal("Expected error for result step not found in workflow state")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	expectedErr := "result step 10 not found in workflow state"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%v', got: %v", expectedErr, err)
	}
}

func TestGetWorkflowEventPayload_ResultStepConfigNotFound(t *testing.T) {
	workflowId := "workflow-123"
	configId := "config-456"
	resultStepId := uint32(10)
	eventId := "event-1"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			resultStepId: {
				StepId:  resultStepId,
				EventId: eventId,
				Status:  model_pb.StepState_COMPLETED,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:            configId,
		Name:          "test_workflow",
		ResultStepIds: []uint32{resultStepId},
		Steps:         []*model_pb.Step{}, // No step configs
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetWorkflowEventPayload(workflowCfg, workflowState)

	if err == nil {
		t.Fatal("Expected error for result step configuration not found")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	expectedErr := "failed to get result step 10 configuration: not found"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%v', got: %v", expectedErr, err)
	}
}

func TestGetWorkflowEventPayload_MissingEventId(t *testing.T) {
	// Test that steps without event IDs are skipped gracefully
	workflowId := "workflow-123"
	configId := "config-456"
	resultStepId1 := uint32(10)
	resultStepId2 := uint32(20)
	eventId2 := "event-2"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			resultStepId1: {
				StepId:  resultStepId1,
				EventId: "", // No event ID
				Status:  model_pb.StepState_COMPLETED,
			},
			resultStepId2: {
				StepId:  resultStepId2,
				EventId: eventId2,
				Status:  model_pb.StepState_COMPLETED,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:            configId,
		Name:          "test_workflow",
		ResultStepIds: []uint32{resultStepId1, resultStepId2},
		Steps: []*model_pb.Step{
			{
				Id:   resultStepId1,
				Name: "step_one",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
			{
				Id:   resultStepId2,
				Name: "step_two",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetWorkflowEventPayload(workflowCfg, workflowState)

	// Should succeed but only include step_two
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	resultOutputs, ok := payload["outputs"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected outputs to be map[string]interface{}")
	}

	// Should only have step_two since step_one has no event ID
	if len(resultOutputs) != 1 {
		t.Errorf("Expected 1 result output, got %d", len(resultOutputs))
	}

	if _, exists := resultOutputs["step_one"]; exists {
		t.Error("Expected step_one to be skipped due to missing event ID")
	}

	if stepTwoEventId, exists := resultOutputs["step_two"]; !exists {
		t.Error("Expected step_two in outputs")
	} else if stepTwoEventId != eventId2 {
		t.Errorf("Expected step_two event ID to be %v, got %v", eventId2, stepTwoEventId)
	}
}

// Tests for GetStepEventPayload

func TestGetStepEventPayload_Success(t *testing.T) {
	// Setup test data
	workflowId := "workflow-123"
	configId := "config-456"
	stepId := uint32(20)
	inputStepId1 := uint32(1)
	inputStepId2 := uint32(10)
	inputEventId1 := "event-input-1"
	inputEventId2 := "event-input-2"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			inputStepId1: {
				StepId:  inputStepId1,
				EventId: inputEventId1,
				Status:  model_pb.StepState_COMPLETED,
			},
			inputStepId2: {
				StepId:  inputStepId2,
				EventId: inputEventId2,
				Status:  model_pb.StepState_COMPLETED,
			},
			stepId: {
				StepId: stepId,
				Status: model_pb.StepState_PENDING_INPUTS,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:   configId,
		Name: "test_workflow",
		Steps: []*model_pb.Step{
			{
				Id:   inputStepId1,
				Name: "input_one",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
			{
				Id:   inputStepId2,
				Name: "input_two",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
				Inputs: []uint32{inputStepId1},
			},
			{
				Id:   stepId,
				Name: "target_step",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
				Inputs: []uint32{inputStepId1, inputStepId2},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	// Execute function
	payload, err := GetStepEventPayload(workflowCfg, workflowState, stepId)

	// Verify results
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if payload == nil {
		t.Fatal("Expected non-nil payload")
	}

	// Check workflowId at top level (flat structure matching WolveflowRequest)
	if payload["workflowId"] != workflowId {
		t.Errorf("Expected workflowId %v, got %v", workflowId, payload["workflowId"])
	}

	// Check stepId at top level
	if payload["stepId"] != stepId {
		t.Errorf("Expected stepId %v, got %v", stepId, payload["stepId"])
	}

	// Check inputs at top level - should contain event IDs instead of payloads
	inputs, ok := payload["inputs"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected inputs to be map[string]interface{}")
	}

	if len(inputs) != 2 {
		t.Errorf("Expected 2 inputs, got %d", len(inputs))
	}

	// Verify input_one contains event ID
	if inputOneEventId, exists := inputs["input_one"]; !exists {
		t.Error("Expected input_one in inputs")
	} else if inputOneEventId != inputEventId1 {
		t.Errorf("Expected input_one event ID to be %v, got %v", inputEventId1, inputOneEventId)
	}

	// Verify input_two contains event ID
	if inputTwoEventId, exists := inputs["input_two"]; !exists {
		t.Error("Expected input_two in inputs")
	} else if inputTwoEventId != inputEventId2 {
		t.Errorf("Expected input_two event ID to be %v, got %v", inputEventId2, inputTwoEventId)
	}
}

func TestGetStepEventPayload_NilWorkflowCfg(t *testing.T) {
	workflowState := &model_pb.WorkflowState{
		WorkflowId: "workflow-123",
	}

	payload, err := GetStepEventPayload(nil, workflowState, 10)

	if err == nil {
		t.Fatal("Expected error for nil workflowCfg")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	if err.Error() != "workflowCfg is required" {
		t.Errorf("Expected 'workflowCfg is required' error, got: %v", err)
	}
}

func TestGetStepEventPayload_NilWorkflowState(t *testing.T) {
	workflowCfg := &configs.Workflow{}

	payload, err := GetStepEventPayload(workflowCfg, nil, 10)

	if err == nil {
		t.Fatal("Expected error for nil workflowState")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	if err.Error() != "workflowState is required" {
		t.Errorf("Expected 'workflowState is required' error, got: %v", err)
	}
}

func TestGetStepEventPayload_StepConfigNotFound(t *testing.T) {
	workflowId := "workflow-123"
	configId := "config-456"
	stepId := uint32(99) // Non-existent step

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps:         map[uint32]*model_pb.StepState{},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:    configId,
		Name:  "test_workflow",
		Steps: []*model_pb.Step{},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetStepEventPayload(workflowCfg, workflowState, stepId)

	if err == nil {
		t.Fatal("Expected error for step configuration not found")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	expectedErr := "failed to get step configuration for step 99: not found"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%v', got: %v", expectedErr, err)
	}
}

func TestGetStepEventPayload_InputStepNotFoundInState(t *testing.T) {
	workflowId := "workflow-123"
	configId := "config-456"
	stepId := uint32(20)
	inputStepId := uint32(10)

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			stepId: {
				StepId: stepId,
				Status: model_pb.StepState_PENDING_INPUTS,
			},
			// inputStepId is missing
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:   configId,
		Name: "test_workflow",
		Steps: []*model_pb.Step{
			{
				Id:   stepId,
				Name: "target_step",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
				Inputs: []uint32{inputStepId},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetStepEventPayload(workflowCfg, workflowState, stepId)

	if err == nil {
		t.Fatal("Expected error for input step not found in workflow state")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	expectedErr := "input step 10 not found for step 20"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%v', got: %v", expectedErr, err)
	}
}

func TestGetStepEventPayload_MissingEventId(t *testing.T) {
	// Test that input steps without event IDs are skipped gracefully
	workflowId := "workflow-123"
	configId := "config-456"
	stepId := uint32(20)
	inputStepId1 := uint32(10)
	inputStepId2 := uint32(15)
	eventId2 := "event-2"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			inputStepId1: {
				StepId:  inputStepId1,
				EventId: "", // No event ID
				Status:  model_pb.StepState_COMPLETED,
			},
			inputStepId2: {
				StepId:  inputStepId2,
				EventId: eventId2,
				Status:  model_pb.StepState_COMPLETED,
			},
			stepId: {
				StepId: stepId,
				Status: model_pb.StepState_PENDING_INPUTS,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:   configId,
		Name: "test_workflow",
		Steps: []*model_pb.Step{
			{
				Id:   inputStepId1,
				Name: "input_one",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
			{
				Id:   inputStepId2,
				Name: "input_two",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
			},
			{
				Id:   stepId,
				Name: "target_step",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
				Inputs: []uint32{inputStepId1, inputStepId2},
			},
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetStepEventPayload(workflowCfg, workflowState, stepId)

	// Should succeed but only include input_two
	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	// Check inputs at top level (flat structure matching WolveflowRequest)
	inputs, ok := payload["inputs"].(map[string]interface{})
	if !ok {
		t.Fatal("Expected inputs to be map[string]interface{}")
	}

	// Should only have input_two since input_one has no event ID
	if len(inputs) != 1 {
		t.Errorf("Expected 1 input, got %d", len(inputs))
	}

	if _, exists := inputs["input_one"]; exists {
		t.Error("Expected input_one to be skipped due to missing event ID")
	}

	if inputTwoEventId, exists := inputs["input_two"]; !exists {
		t.Error("Expected input_two in inputs")
	} else if inputTwoEventId != eventId2 {
		t.Errorf("Expected input_two event ID to be %v, got %v", eventId2, inputTwoEventId)
	}
}

func TestGetStepEventPayload_InputStepConfigNotFound(t *testing.T) {
	// Test error when input step configuration cannot be found
	workflowId := "workflow-123"
	configId := "config-456"
	stepId := uint32(20)
	inputStepId := uint32(10)
	eventId := "event-1"

	workflowState := &model_pb.WorkflowState{
		WorkflowId:    workflowId,
		WorkflowCfgId: configId,
		Steps: map[uint32]*model_pb.StepState{
			inputStepId: {
				StepId:  inputStepId,
				EventId: eventId,
				Status:  model_pb.StepState_COMPLETED,
			},
			stepId: {
				StepId: stepId,
				Status: model_pb.StepState_PENDING_INPUTS,
			},
		},
	}

	workflowCfgProto := &model_pb.Workflow{
		Id:   configId,
		Name: "test_workflow",
		Steps: []*model_pb.Step{
			{
				Id:   stepId,
				Name: "target_step",
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://test"}},
							},
						},
					},
				},
				Inputs: []uint32{inputStepId},
			},
			// inputStepId configuration is missing
		},
	}

	workflowCfg, err := configs.NewWorkflow(workflowCfgProto)
	if err != nil {
		t.Fatalf("Failed to create workflow config: %v", err)
	}

	payload, err := GetStepEventPayload(workflowCfg, workflowState, stepId)

	if err == nil {
		t.Fatal("Expected error for input step configuration not found")
	}

	if payload != nil {
		t.Error("Expected nil payload on error")
	}

	expectedErr := "failed to get step configuration for input step 10: not found"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%v', got: %v", expectedErr, err)
	}
}
