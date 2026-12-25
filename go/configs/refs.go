// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// Reference describes a single inbound reference to a config entity.
// Kind is "workflow" or "trigger", Id and Name identify the referencing entity.
type Reference struct {
	Kind string
	Id   string
	Name string
}

func workflowLabel(w *model_pb.Workflow) Reference {
	name := w.GetName()
	if name == "" {
		name = w.GetId()
	}
	return Reference{Kind: "workflow", Id: w.GetId(), Name: name}
}

func triggerLabel(t *triggers_pb.Trigger) Reference {
	name := t.GetName()
	if name == "" {
		name = t.GetTriggerId()
	}
	return Reference{Kind: "trigger", Id: t.GetTriggerId(), Name: name}
}

// WorkflowsReferencingProcessor returns the workflows that reference processorID
// via any step's processor_id oneof. Inline processor definitions are not counted.
func WorkflowsReferencingProcessor(workflows []*model_pb.Workflow, processorID string) []Reference {
	if processorID == "" {
		return nil
	}
	var refs []Reference
	for _, w := range workflows {
		if w == nil {
			continue
		}
		for _, step := range w.GetSteps() {
			if step.GetProcessorId() == processorID {
				refs = append(refs, workflowLabel(w))
				break
			}
		}
	}
	return refs
}

// WorkflowsReferencingSubWorkflow returns the workflows that reference workflowCfgID
// via any step's sub_workflow.workflow_cfg_id oneof. The workflow with id == workflowCfgID
// is excluded (a workflow doesn't block its own deletion via self-reference).
// Inline sub-workflow definitions are not counted.
func WorkflowsReferencingSubWorkflow(workflows []*model_pb.Workflow, workflowCfgID string) []Reference {
	if workflowCfgID == "" {
		return nil
	}
	var refs []Reference
	for _, w := range workflows {
		if w == nil || w.GetId() == workflowCfgID {
			continue
		}
		for _, step := range w.GetSteps() {
			if step.GetWorkflowCfgId() == workflowCfgID {
				refs = append(refs, workflowLabel(w))
				break
			}
		}
	}
	return refs
}

// TriggersReferencingWorkflow returns the triggers whose workflow_cfg_id matches workflowCfgID.
// Inline workflow definitions are not counted.
func TriggersReferencingWorkflow(triggers []*triggers_pb.Trigger, workflowCfgID string) []Reference {
	if workflowCfgID == "" {
		return nil
	}
	var refs []Reference
	for _, t := range triggers {
		if t == nil {
			continue
		}
		if t.GetWorkflowCfgId() == workflowCfgID {
			refs = append(refs, triggerLabel(t))
		}
	}
	return refs
}
