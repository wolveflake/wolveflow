// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func stateBranchWorkflow(t *testing.T) *configs.Workflow {
	t.Helper()
	processor := func() *model_pb.Step_Processor {
		return &model_pb.Step_Processor{Processor: &model_pb.Processor{Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
			Lambdas: []*model_pb.Lambda{{Url: "http://example.test/lambda"}},
		}}}}
	}
	wf, err := configs.NewWorkflow(&model_pb.Workflow{
		Id:   "branch-state",
		Name: "branch-state",
		Steps: []*model_pb.Step{
			{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "faq"}, {Name: "continue"}}, ProcessorRef: processor()},
			{Id: 2, Name: "faq", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"faq"}}}, ProcessorRef: processor()},
			{Id: 3, Name: "normal", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: processor()},
		},
		ResultStepIds: []uint32{2, 3},
	})
	require.NoError(t, err)
	return wf
}

func TestActiveWorkflowStepsUsesPersistedSelection(t *testing.T) {
	wf := stateBranchWorkflow(t)
	state := &model_pb.WorkflowState{Steps: map[uint32]*model_pb.StepState{
		0: {StepId: 0, Status: model_pb.StepState_COMPLETED},
		1: {StepId: 1, Status: model_pb.StepState_COMPLETED, SelectedNextStepId: 2},
		2: {StepId: 2, Status: model_pb.StepState_COMPLETED},
	}}

	active, resolved := activeWorkflowSteps(wf, state)
	require.True(t, resolved)
	require.True(t, active[2])
	require.False(t, active[3])
	require.True(t, IsWorkflowCompleted(wf, state))
}

func TestActiveWorkflowStepsWaitsForRouterDecision(t *testing.T) {
	wf := stateBranchWorkflow(t)
	state := &model_pb.WorkflowState{Steps: map[uint32]*model_pb.StepState{
		0: {StepId: 0, Status: model_pb.StepState_COMPLETED},
		1: {StepId: 1, Status: model_pb.StepState_EVENT_IN_PROGRESS},
	}}

	_, resolved := activeWorkflowSteps(wf, state)
	require.False(t, resolved)
	require.False(t, IsWorkflowCompleted(wf, state))
}

func TestHandleEventStateUpdateActivatesOnlySelectedBranch(t *testing.T) {
	wf := stateBranchWorkflow(t)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	state.proto.Steps[1] = &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
	}

	err := state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:            "router-output",
		WorkflowId:         state.proto.GetWorkflowId(),
		StepId:             1,
		SelectedNextStepId: 2,
	})
	require.NoError(t, err)
	require.Equal(t, uint32(2), state.proto.Steps[1].GetSelectedNextStepId())
	require.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, state.proto.Steps[2].GetStatus())
	require.Nil(t, state.proto.Steps[3])
}

func TestHandleEventStateUpdateRejectsTargetOutsideBranches(t *testing.T) {
	wf := stateBranchWorkflow(t)
	backend := newTestBackend(t)
	state := NewWorkflowState(wf, backend.clientParams())
	state.proto.Steps[1] = &model_pb.StepState{StepId: 1, Status: model_pb.StepState_EVENT_IN_PROGRESS}

	err := state.HandleEventStateUpdate(&model_pb.EventState{
		EventId:            "router-output",
		WorkflowId:         state.proto.GetWorkflowId(),
		StepId:             1,
		SelectedNextStepId: 99,
	})
	require.ErrorContains(t, err, "outside its configured branches")
}

func TestConditionalFanInStaysInactiveWhenRouterSelectedSibling(t *testing.T) {
	processor := func() *model_pb.Step_Processor {
		return &model_pb.Step_Processor{Processor: &model_pb.Processor{Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
			Lambdas: []*model_pb.Lambda{{Url: "http://example.test/lambda"}},
		}}}}
	}
	wf, err := configs.NewWorkflow(&model_pb.Workflow{
		Id: "conditional-fan-in", Name: "conditional-fan-in",
		Steps: []*model_pb.Step{
			{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "faq"}, {Name: "continue"}}, ProcessorRef: processor()},
			{Id: 2, Name: "independent", Inputs: []uint32{0}, ProcessorRef: processor()},
			{Id: 3, Name: "selected", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"faq"}}}, ProcessorRef: processor()},
			{Id: 4, Name: "not_selected", Dependencies: []*model_pb.StepDependency{
				{StepId: 1, Branches: []string{"continue"}},
				{StepId: 2},
			}, ProcessorRef: processor()},
		},
		ResultStepIds: []uint32{3, 4},
	})
	require.NoError(t, err)
	state := &WorkflowState{workflowCfg: wf, proto: &model_pb.WorkflowState{Steps: map[uint32]*model_pb.StepState{
		1: {StepId: 1, Status: model_pb.StepState_COMPLETED, SelectedNextStepId: 3},
		2: {StepId: 2, Status: model_pb.StepState_COMPLETED},
	}}}

	ready, err := state.areAllInputsCompleted(4)
	require.NoError(t, err)
	require.False(t, ready)
}
