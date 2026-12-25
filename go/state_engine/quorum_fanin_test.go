// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Fan-out workflow with a quorum fan-in: entry -> (a, b) -> merge, where
// merge activates after min_ready_inputs of its inputs finish.
const quorumWorkflowJSON = `{
  "workflows": [
    {
      "id": "3000",
      "name": "quorum_demo",
      "result_step_ids": [3],
      "steps": [
        {
          "id": 1,
          "name": "input_a",
          "inputs": [0],
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/a"}]}}
        },
        {
          "id": 2,
          "name": "input_b",
          "inputs": [0],
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/b"}]}}
        },
        {
          "id": 3,
          "name": "merge",
          "inputs": [1, 2],
          "min_ready_inputs": %d,
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/merge"}]}}
        }
      ]
    }
  ]
}`

func loadQuorumWorkflow(t *testing.T, minReady int) *configs.Workflow {
	t.Helper()
	cfgProto, err := configs.ParseConfigsJson([]byte(fmt.Sprintf(quorumWorkflowJSON, minReady)))
	require.NoError(t, err)
	cfg, err := configs.NewConfigs(auth.TestContext("test-org", "test-user"), cfgProto)
	require.NoError(t, err)
	wf, err := cfg.WorkflowByName("quorum_demo")
	require.NoError(t, err)
	return wf
}

// With min_ready_inputs=1 the fan-in activates on the first finished input
// while the sibling is still in flight, and the payload only references the
// completed input's output event.
func TestQuorumFanIn_ActivatesOnFirstReadyInput(t *testing.T) {
	wf := loadQuorumWorkflow(t, 1)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)

	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-1",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     1,
		Mtime:      baseTime + 1,
	}))

	require.NotNil(t, state.proto.Steps[3], "quorum fan-in should have activated on 1 of 2 inputs")
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[3].Status)
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[2].Status,
		"sibling input should still be in flight")

	payload, err := GetStepEventPayload(wf, state.proto, 3)
	require.NoError(t, err)
	inputs := payload["inputs"].(map[string]interface{})
	assert.Equal(t, "evt-out-1", inputs["input_a"])
	_, hasB := inputs["input_b"]
	assert.False(t, hasB, "in-flight input must not appear in the fan-in payload")

	// The straggler completing later is harmless: the fan-in is already
	// running and is not re-activated.
	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-2",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     2,
		Mtime:      baseTime + 2,
	}))
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[2].Status)
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[3].Status)
}

// With min_ready_inputs=2 (== all inputs) behavior matches ALL semantics.
func TestQuorumFanIn_FullQuorumWaitsForAll(t *testing.T) {
	wf := loadQuorumWorkflow(t, 2)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)

	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-1",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     1,
		Mtime:      baseTime + 1,
	}))
	if s, ok := state.proto.Steps[3]; ok {
		assert.Equal(t, model_pb.StepState_PENDING_INPUTS, s.Status)
	}

	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-2",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     2,
		Mtime:      baseTime + 2,
	}))
	require.NotNil(t, state.proto.Steps[3])
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[3].Status)
}

// min_ready_inputs larger than the input count is rejected at validation.
func TestQuorumValidation_RejectsOversizedQuorum(t *testing.T) {
	cfgProto, err := configs.ParseConfigsJson([]byte(fmt.Sprintf(quorumWorkflowJSON, 3)))
	require.NoError(t, err)
	_, err = configs.NewConfigs(auth.TestContext("test-org", "test-user"), cfgProto)
	require.ErrorContains(t, err, "min_ready_inputs")
}
