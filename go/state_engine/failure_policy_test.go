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
	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Fan-out workflow: entry -> (flaky, steady) -> merge. The flaky step's
// on_failure policy is parameterized per test.
const failurePolicyWorkflowJSON = `{
  "workflows": [
    {
      "id": "2000",
      "name": "failure_policy_demo",
      "result_step_ids": [3],
      "steps": [
        {
          "id": 1,
          "name": "flaky",
          "inputs": [0],
          %s
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/flaky"}]}}
        },
        {
          "id": 2,
          "name": "steady",
          "inputs": [0],
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/steady"}]}}
        },
        {
          "id": 3,
          "name": "merge",
          "inputs": [1, 2],
          "input_mappings": {"flaky_out": "flaky.result.value"},
          "processor": {"http": {"lambdas": [{"url": "http://localhost:8080/merge"}]}}
        }
      ]
    }
  ]
}`

func loadFailurePolicyWorkflow(t *testing.T, onFailureJSON string) *configs.Workflow {
	t.Helper()
	cfgProto, err := configs.ParseConfigsJson([]byte(fmt.Sprintf(failurePolicyWorkflowJSON, onFailureJSON)))
	require.NoError(t, err)
	cfg, err := configs.NewConfigs(auth.TestContext("test-org", "test-user"), cfgProto)
	require.NoError(t, err)
	wf, err := cfg.WorkflowByName("failure_policy_demo")
	require.NoError(t, err)
	return wf
}

// activateFanOut puts steps 1 and 2 in EVENT_IN_PROGRESS as the frontend
// would after dispatching the fan-out events.
func activateFanOut(state *WorkflowState, baseTime int64) {
	for _, id := range []uint32{1, 2} {
		state.proto.Steps[id] = &model_pb.StepState{
			StepId:  id,
			Status:  model_pb.StepState_EVENT_IN_PROGRESS,
			EventId: fmt.Sprintf("evt-in-%d", id),
			Mtime:   baseTime,
		}
	}
	state.proto.Status = model_pb.WorkflowState_IN_PROGRESS
}

func failureEvent(workflowID string, stepID uint32, baseTime int64) *model_pb.EventState {
	return &model_pb.EventState{
		EventId:    fmt.Sprintf("evt-in-%d", stepID),
		WorkflowId: workflowID,
		StepId:     stepID,
		Mtime:      baseTime + 1,
		Error:      "lambda call failed after retries: status 500",
	}
}

func TestStepFailure_DefaultPolicyFailsWorkflow(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, "")
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)

	require.NoError(t, state.HandleEventStateUpdate(failureEvent(state.proto.GetWorkflowId(), 1, baseTime)))

	assert.Equal(t, model_pb.StepState_FAILED, state.proto.Steps[1].Status)
	assert.Equal(t, model_pb.WorkflowState_FAILED, state.proto.Status)
	// The fan-in step must not have been activated.
	if s, ok := state.proto.Steps[3]; ok {
		assert.Equal(t, model_pb.StepState_PENDING_INPUTS, s.Status)
	}
}

func TestStepFailure_SkipPolicyContinuesFanIn(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t, `"on_failure": {"action": "FAILURE_ACTION_SKIP"},`)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)

	// Flaky step fails with SKIP policy: recorded as SKIPPED, workflow continues.
	require.NoError(t, state.HandleEventStateUpdate(failureEvent(state.proto.GetWorkflowId(), 1, baseTime)))
	assert.Equal(t, model_pb.StepState_SKIPPED, state.proto.Steps[1].Status)
	assert.Empty(t, state.proto.Steps[1].EventId,
		"skipped step must not keep its dispatched input event id: downstream payload assembly would try to fetch it as an output event")
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)

	// Steady step completes: fan-in has COMPLETED + SKIPPED inputs and must activate.
	require.NoError(t, state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:    "evt-out-2",
		WorkflowId: state.proto.GetWorkflowId(),
		StepId:     2,
		Mtime:      baseTime + 2,
	}))
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[2].Status)
	require.NotNil(t, state.proto.Steps[3], "fan-in step should have been activated")
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[3].Status)
}

func TestStepFailure_DefaultOutputCompletesStep(t *testing.T) {
	wf := loadFailurePolicyWorkflow(t,
		`"on_failure": {"action": "FAILURE_ACTION_DEFAULT_OUTPUT", "default_output": {"value": "fallback"}},`)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	baseTime := int64(1000)
	activateFanOut(state, baseTime)

	require.NoError(t, state.HandleEventStateUpdate(failureEvent(state.proto.GetWorkflowId(), 1, baseTime)))

	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)
	assert.NotEmpty(t, state.proto.Steps[1].EventId, "synthesized output event id expected")
	assert.NotEqual(t, "evt-in-1", state.proto.Steps[1].EventId)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)
}

func TestValidateFailurePolicy(t *testing.T) {
	// default_output without the matching action is rejected.
	_, err := configs.NewConfigs(auth.TestContext("test-org", "test-user"),
		mustParse(t, fmt.Sprintf(failurePolicyWorkflowJSON,
			`"on_failure": {"action": "FAILURE_ACTION_SKIP", "default_output": {"x": 1}},`)))
	require.ErrorContains(t, err, "default_output")

	// DEFAULT_OUTPUT without default_output is rejected.
	_, err = configs.NewConfigs(auth.TestContext("test-org", "test-user"),
		mustParse(t, fmt.Sprintf(failurePolicyWorkflowJSON,
			`"on_failure": {"action": "FAILURE_ACTION_DEFAULT_OUTPUT"},`)))
	require.ErrorContains(t, err, "default_output")
}

func mustParse(t *testing.T, jsonStr string) *configs_pb.Config {
	t.Helper()
	cfgProto, err := configs.ParseConfigsJson([]byte(jsonStr))
	require.NoError(t, err)
	return cfgProto
}
