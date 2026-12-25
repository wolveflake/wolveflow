// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// A deadline firing for a step that is still in flight (and still in flight
// in the store) must apply the step's failure policy: FAIL by default.
func TestCheckStepDeadline_StuckStepFailsWorkflow(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, "")
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)
	require.NoError(t, state.PersistState(false))

	state.checkStepDeadline(1, "evt-in-1")

	assert.Equal(t, model_pb.StepState_FAILED, state.proto.Steps[1].Status)
	assert.Equal(t, model_pb.WorkflowState_FAILED, state.proto.Status)
}

// With a SKIP policy the deadline degrades the stuck step instead of failing
// the run, and fan-in proceeds once the sibling completes.
func TestCheckStepDeadline_SkipPolicyDegrades(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, `"on_failure": {"action": "FAILURE_ACTION_SKIP"},`)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)
	require.NoError(t, state.PersistState(false))

	state.checkStepDeadline(1, "evt-in-1")
	assert.Equal(t, model_pb.StepState_SKIPPED, state.proto.Steps[1].Status)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)

	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-2",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     2,
		Mtime:      baseTime + 2,
	}))
	require.NotNil(t, state.proto.Steps[3], "fan-in step should have been activated")
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[3].Status)
}

// A deadline firing after the step already completed (or was re-activated
// with a different event) must be a no-op.
func TestCheckStepDeadline_ProgressedStepIsNoop(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, "")
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)
	state.proto.Steps[1].Status = model_pb.StepState_COMPLETED
	require.NoError(t, state.PersistState(false))

	state.checkStepDeadline(1, "evt-in-1")

	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)
	assert.NotEqual(t, model_pb.WorkflowState_FAILED, state.proto.Status)
}

// Deadlines only apply to bounded (HTTP/integration) processors; a stale
// event id also must never fail a step that moved on to a newer event.
func TestCheckStepDeadline_StaleEventIdIsNoop(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, "")
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)
	state.proto.Steps[1].EventId = "evt-in-1-retry"
	require.NoError(t, state.PersistState(false))

	state.checkStepDeadline(1, "evt-in-1")

	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[1].Status)
	assert.NotEqual(t, model_pb.WorkflowState_FAILED, state.proto.Status)
}
