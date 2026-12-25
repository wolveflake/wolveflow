// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"strings"
	"testing"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func TestWorkflow_SetWorkflowState(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.WorkflowState{WorkflowId: "workflow1"}
	_, err := w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
}

func TestWorkflow_SetWorkflowState_NilState(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: nil})
	if err == nil {
		t.Error("Expected error for nil workflow state")
	}
	if !strings.Contains(err.Error(), "workflow state cannot be nil") {
		t.Errorf("Expected error message about nil workflow state, got: %v", err)
	}
}

func TestWorkflow_SetWorkflowState_EmptyId(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.WorkflowState{WorkflowId: ""}
	_, err := w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state})
	if err == nil {
		t.Error("Expected error for empty workflow id")
	}
	if !strings.Contains(err.Error(), "workflow id cannot be empty") {
		t.Errorf("Expected error message about empty workflow id, got: %v", err)
	}
}

func TestWorkflow_GetWorkflowState(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.WorkflowState{WorkflowId: "workflow1"}
	w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state})

	resp, err := w.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: "workflow1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.WorkflowState.WorkflowId != "workflow1" {
		t.Errorf("Expected workflow id 'workflow1', got: %s", resp.WorkflowState.WorkflowId)
	}
}

func TestWorkflow_GetWorkflowState_NotFound(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := w.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: "nonexistent"})
	if err == nil {
		t.Error("Expected error for non-existent workflow")
	}
	if !strings.Contains(err.Error(), "workflow state not found") {
		t.Errorf("Expected error message about workflow state not found, got: %v", err)
	}
}

func TestWorkflow_GetWorkflowState_EmptyId(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := w.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: ""})
	if err == nil {
		t.Error("Expected error for empty workflow id")
	}
	if !strings.Contains(err.Error(), "workflow id cannot be empty") {
		t.Errorf("Expected error message about empty workflow id, got: %v", err)
	}
}

func TestWorkflow_UpdateWorkflowState(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")

	state1 := &model_pb.WorkflowState{WorkflowId: "workflow1"}
	w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state1})

	state2 := &model_pb.WorkflowState{WorkflowId: "workflow1"}
	w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state2})

	resp, err := w.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: "workflow1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.WorkflowState.WorkflowId != "workflow1" {
		t.Errorf("Expected workflow id 'workflow1', got: %s", resp.WorkflowState.WorkflowId)
	}
}

func TestWorkflow_Concurrent(t *testing.T) {
	w := NewWorkflowStateStore()
	ctx := auth.TestContext("test-org", "test-user")
	done := make(chan bool)

	for i := 0; i < 10; i++ {
		go func(idx int) {
			state := &model_pb.WorkflowState{WorkflowId: string(rune('a' + idx))}
			if _, err := w.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: state}); err != nil {
				t.Errorf("Failed to persist workflow state: %v", err)
			}
			done <- true
		}(i)
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	for i := 0; i < 10; i++ {
		id := string(rune('a' + i))
		if _, err := w.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{WorkflowId: id}); err != nil {
			t.Errorf("Failed to get workflow state %s: %v", id, err)
		}
	}
}
