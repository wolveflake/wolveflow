// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"strconv"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// WalkInlineProcessors calls fn for every processor defined inline in a step
// of wf, including steps of inline sub-workflows, in step order.
//
// path identifies the step stably across saves: "step-1" for a top-level
// step, "step-1", "step-3" for step 3 of step 1's inline sub-workflow. It does
// not include the workflow ID; callers that need a globally unique name add
// their own prefix. Processors referenced by ID are not visited.
func WalkInlineProcessors(wf *model_pb.Workflow, fn func(path []string, p *model_pb.Processor) error) error {
	return walkInlineProcessors(wf, nil, fn)
}

func walkInlineProcessors(wf *model_pb.Workflow, prefix []string, fn func([]string, *model_pb.Processor) error) error {
	for _, step := range wf.GetSteps() {
		path := append(append([]string(nil), prefix...), "step-"+strconv.FormatUint(uint64(step.GetId()), 10))
		if p := step.GetProcessor(); p != nil {
			if err := fn(path, p); err != nil {
				return err
			}
		}
		if sub := step.GetWorkflowCfg(); sub != nil {
			if err := walkInlineProcessors(sub, path, fn); err != nil {
				return err
			}
		}
	}
	return nil
}
