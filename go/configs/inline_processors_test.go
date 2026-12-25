// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func TestWalkInlineProcessors(t *testing.T) {
	wf := &model_pb.Workflow{Steps: []*model_pb.Step{
		{Id: 1, ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{Id: "a"}}},
		{Id: 2, ProcessorRef: &model_pb.Step_ProcessorId{ProcessorId: "by-ref"}},
		{Id: 3, SubWorkflow: &model_pb.Step_WorkflowCfg{WorkflowCfg: &model_pb.Workflow{Steps: []*model_pb.Step{
			{Id: 1, ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{Id: "nested"}}},
		}}}},
	}}

	var got []string
	err := WalkInlineProcessors(wf, func(path []string, p *model_pb.Processor) error {
		got = append(got, strings.Join(path, "/")+"="+p.GetId())
		return nil
	})
	assert.NoError(t, err)
	assert.Equal(t, []string{"step-1=a", "step-3/step-1=nested"}, got)
}

func TestWalkInlineProcessorsStopsOnError(t *testing.T) {
	wf := &model_pb.Workflow{Steps: []*model_pb.Step{
		{Id: 1, ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{}}},
		{Id: 2, ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{}}},
	}}
	calls := 0
	boom := errors.New("boom")
	err := WalkInlineProcessors(wf, func([]string, *model_pb.Processor) error { calls++; return boom })
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, 1, calls)
	assert.NoError(t, WalkInlineProcessors(nil, func([]string, *model_pb.Processor) error { return boom }))
}
