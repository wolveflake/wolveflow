// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func TestNewWorkflowBuildsIndexes(t *testing.T) {
	wfProto := &model_pb.Workflow{
		Id:          "10",
		Name:        "test-flow",
		Description: "example workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "first",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/a"}},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "second",
				Inputs: []uint32{0, 1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/b"}},
							},
						},
					},
				},
			},
		},
	}

	wf, err := NewWorkflow(wfProto)
	assert.NoError(t, err)
	assert.Equal(t, "10", wf.Id())
	assert.Equal(t, "test-flow", wf.Name())
	assert.Equal(t, "example workflow", wf.Description())
	assert.Len(t, wf.Steps, 2)

	byID, err := wf.StepById(1)
	assert.NoError(t, err)
	assert.Equal(t, "first", byID.Name())

	byName, err := wf.StepByName("second")
	assert.NoError(t, err)
	assert.Equal(t, uint32(2), byName.Id())

	stepsByInput, err := wf.StepsByInput(1)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{2}, stepsByInput)
}

func TestResultStepIds_WithExplicitResultStepIds(t *testing.T) {
	wfProto := &model_pb.Workflow{
		Id:            "20",
		Name:          "test-flow-with-results",
		Description:   "workflow with explicit result step ids",
		ResultStepIds: []uint32{1, 3},
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "first",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/a"}},
							},
						},
					},
				},
			},
			{
				Id:     2,
				Name:   "second",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/b"}},
							},
						},
					},
				},
			},
			{
				Id:     3,
				Name:   "third",
				Inputs: []uint32{2},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/c"}},
							},
						},
					},
				},
			},
		},
	}

	wf, err := NewWorkflow(wfProto)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{1, 3}, wf.ResultStepIds())
}

func TestResultStepIds_DefaultsToHighestStepId(t *testing.T) {
	wfProto := &model_pb.Workflow{
		Id:          "30",
		Name:        "test-flow-default-results",
		Description: "workflow without explicit result step ids",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "first",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/a"}},
							},
						},
					},
				},
			},
			{
				Id:     5,
				Name:   "second",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/b"}},
							},
						},
					},
				},
			},
			{
				Id:     3,
				Name:   "third",
				Inputs: []uint32{1},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{{Url: "http://example.com/c"}},
							},
						},
					},
				},
			},
		},
	}

	wf, err := NewWorkflow(wfProto)
	assert.NoError(t, err)
	assert.Equal(t, []uint32{5}, wf.ResultStepIds())
}
