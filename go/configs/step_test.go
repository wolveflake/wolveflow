// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"testing"

	"github.com/stretchr/testify/assert"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func TestNewStep(t *testing.T) {
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "example",
		Inputs: []uint32{0},
		ProcessorRef: &model_pb.Step_Processor{
			Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{
					Http: &model_pb.HttpProcessor{
						Lambdas: []*model_pb.Lambda{{Url: "http://example.com"}},
					},
				},
			},
		},
	}

	step, err := newStep(stepProto, nil)
	assert.NoError(t, err)
	assert.Equal(t, uint32(1), step.Id())
	assert.Equal(t, "example", step.Name())
	assert.Equal(t, []uint32{0}, step.Inputs())
	assert.NotNil(t, step.Processor)
}

func TestNewStepMissingFields(t *testing.T) {
	_, err := newStep(&model_pb.Step{
		Id:           0,
		Name:         "",
		Inputs:       []uint32{},
		ProcessorRef: nil,
	}, nil)
	assert.Error(t, err)
}

func TestNewStepProcessorlessWithSubWorkflowId(t *testing.T) {
	// Step without processor but with workflow_cfg_id should be valid
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "processorless_step",
		Inputs: []uint32{0},
		// No ProcessorRef
		SubWorkflow: &model_pb.Step_WorkflowCfgId{
			WorkflowCfgId: "sub-workflow-123",
		},
	}

	step, err := newStep(stepProto, nil)
	assert.NoError(t, err)
	assert.Equal(t, uint32(1), step.Id())
	assert.Equal(t, "processorless_step", step.Name())
	assert.Nil(t, step.Processor, "Processor should be nil for processor-less step")
	assert.False(t, step.HasProcessor(), "HasProcessor should return false")
	assert.True(t, step.HasSubWorkflow(), "HasSubWorkflow should return true")
}

func TestNewStepProcessorlessWithInlineSubWorkflow(t *testing.T) {
	// Step without processor but with inline workflow_cfg should be valid
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "processorless_inline_step",
		Inputs: []uint32{0},
		// No ProcessorRef
		SubWorkflow: &model_pb.Step_WorkflowCfg{
			WorkflowCfg: &model_pb.Workflow{
				Name: "inline_sub_workflow",
				Steps: []*model_pb.Step{
					{
						Id:     1,
						Name:   "sub_step_1",
						Inputs: []uint32{0},
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas: []*model_pb.Lambda{{Url: "http://example.com/sub"}},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	step, err := newStep(stepProto, nil)
	assert.NoError(t, err)
	assert.Equal(t, uint32(1), step.Id())
	assert.Nil(t, step.Processor, "Processor should be nil for processor-less step")
	assert.False(t, step.HasProcessor(), "HasProcessor should return false")
	assert.True(t, step.HasSubWorkflow(), "HasSubWorkflow should return true")
}

func TestNewStepProcessorlessWithoutSubWorkflow(t *testing.T) {
	// Step without processor and without sub_workflow should fail validation
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "invalid_step",
		Inputs: []uint32{0},
		// No ProcessorRef
		// No SubWorkflow
	}

	_, err := newStep(stepProto, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "processor is required")
	assert.Contains(t, err.Error(), "unless sub_workflow is defined")
}

func TestStepHasProcessorAndSubWorkflow(t *testing.T) {
	// Step with both processor and sub_workflow
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "both_step",
		Inputs: []uint32{0},
		ProcessorRef: &model_pb.Step_Processor{
			Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{
					Http: &model_pb.HttpProcessor{
						Lambdas: []*model_pb.Lambda{{Url: "http://example.com"}},
					},
				},
			},
		},
		SubWorkflow: &model_pb.Step_WorkflowCfgId{
			WorkflowCfgId: "sub-workflow-123",
		},
	}

	step, err := newStep(stepProto, nil)
	assert.NoError(t, err)
	assert.NotNil(t, step.Processor)
	assert.True(t, step.HasProcessor(), "HasProcessor should return true")
	assert.True(t, step.HasSubWorkflow(), "HasSubWorkflow should return true")
}

func TestStepHasProcessorNoSubWorkflow(t *testing.T) {
	// Step with processor but no sub_workflow
	stepProto := &model_pb.Step{
		Id:     1,
		Name:   "processor_only_step",
		Inputs: []uint32{0},
		ProcessorRef: &model_pb.Step_Processor{
			Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{
					Http: &model_pb.HttpProcessor{
						Lambdas: []*model_pb.Lambda{{Url: "http://example.com"}},
					},
				},
			},
		},
		// No SubWorkflow
	}

	step, err := newStep(stepProto, nil)
	assert.NoError(t, err)
	assert.NotNil(t, step.Processor)
	assert.True(t, step.HasProcessor(), "HasProcessor should return true")
	assert.False(t, step.HasSubWorkflow(), "HasSubWorkflow should return false")
}
