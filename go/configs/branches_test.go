// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func branchTestProcessor() *model_pb.Processor {
	return &model_pb.Processor{Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
		Lambdas: []*model_pb.Lambda{{Url: "http://example.test/lambda"}},
	}}}
}

func branchTestRouterProcessor(branches ...*model_pb.Branch) *model_pb.Processor {
	processor := branchTestProcessor()
	routes := make([]any, 0, len(branches))
	for _, branch := range branches {
		routes = append(routes, map[string]any{"name": branch.GetName(), "description": branch.GetDescription()})
	}
	processor.ConfigurationValues, _ = structpb.NewStruct(map[string]any{"routes": routes})
	return processor
}

func branchTestWorkflow(steps ...*model_pb.Step) *Workflow {
	wf, err := NewWorkflow(&model_pb.Workflow{
		Id:            "branch-test",
		Name:          "branch-test",
		Steps:         steps,
		ResultStepIds: []uint32{2, 3, 4},
	})
	if err != nil {
		panic(err)
	}
	return wf
}

func TestValidateBranchesAllowsSharedTarget(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestRouterProcessor(&model_pb.Branch{Name: "faq"}, &model_pb.Branch{Name: "billing"}, &model_pb.Branch{Name: "continue"})}},
		&model_pb.Step{Id: 2, Name: "shared", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"faq", "billing", "continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2}

	require.NoError(t, Validate(wf))
	routes := wf.BranchTargetsByInput(1)
	require.Len(t, routes, 3)
	for _, route := range routes {
		require.Equal(t, uint32(2), route.TargetStepID)
	}
}

func TestValidateBranchesRequiresContinue(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "faq"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "faq", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"faq"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2}

	require.ErrorContains(t, Validate(wf), "must define a continue branch")
}

func TestValidateBranchesRejectsExclusiveFanIn(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "faq"}, {Name: "continue"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "faq", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"faq"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 3, Name: "normal", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 4, Name: "impossible_join", Inputs: []uint32{2, 3}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)

	require.ErrorContains(t, Validate(wf), "requires mutually exclusive paths")
}

func TestValidateBranchesRejectsUnroutedDirectConsumer(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "continue"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "selected", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 3, Name: "unrouted", Inputs: []uint32{1}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2, 3}

	require.ErrorContains(t, Validate(wf), "downstream step 3 has an unconditional dependency")
}

func TestValidateBranchesRejectsUnconnectedBranch(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "faq"}, {Name: "continue"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "selected", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2}

	require.ErrorContains(t, Validate(wf), `branch "faq" in branch-test workflow is not connected`)
}

func TestValidateDependenciesRejectsUndefinedBranch(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "continue"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "target", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"missing"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2}

	require.ErrorContains(t, Validate(wf), `references undefined branch "missing"`)
}

func TestValidateBranchesRejectsBranchConnectedToMultipleTargets(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "router", Inputs: []uint32{0}, Branches: []*model_pb.Branch{{Name: "continue"}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 2, Name: "target_a", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
		&model_pb.Step{Id: 3, Name: "target_b", Dependencies: []*model_pb.StepDependency{{StepId: 1, Branches: []string{"continue"}}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{2, 3}

	require.ErrorContains(t, Validate(wf), `branch "continue" in branch-test workflow is connected to multiple target steps`)
}

func TestValidateDependenciesRejectsMixedInputRepresentations(t *testing.T) {
	wf := branchTestWorkflow(
		&model_pb.Step{Id: 1, Name: "first", Inputs: []uint32{0}, Dependencies: []*model_pb.StepDependency{{StepId: 0}}, ProcessorRef: &model_pb.Step_Processor{Processor: branchTestProcessor()}},
	)
	wf.resultStepIds = []uint32{1}

	require.ErrorContains(t, Validate(wf), "either inputs or dependencies, not both")
}

func TestParseAndValidateTypedDependencies(t *testing.T) {
	cfg, err := ParseConfigsJson([]byte(`{
  "workflows": [{
    "id": "typed-dependencies",
    "name": "typed-dependencies",
    "steps": [
      {
        "id": 1,
        "name": "router",
        "inputs": [0],
        "processor": {
          "http": {"lambdas": [{"url": "http://example.test/router"}]},
          "configuration_values": {
            "routes": [{"name": "continue", "description": "default path"}]
          }
        }
      },
      {
        "id": 2,
        "name": "target",
        "dependencies": [{
          "step_id": 1,
          "branches": ["continue"]
        }],
        "processor": {"http": {"lambdas": [{"url": "http://example.test/target"}]}}
      }
    ],
    "result_step_ids": [2]
  }]
}`))
	require.NoError(t, err)
	require.Len(t, cfg.GetWorkflows(), 1)
	wf, err := NewWorkflow(cfg.GetWorkflows()[0])
	require.NoError(t, err)
	require.NoError(t, Validate(wf))
	require.Equal(t, []uint32{1}, wf.Steps[1].Inputs())
}
