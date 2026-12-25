// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"fmt"
	"strings"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

const (
	// entryStepId is the id of the entry step.
	entryStepId = 0
	// entryStepName is the name of the entry step.
	entryStepName = "entry"
)

// Workflow represents a workflow consisting of multiple steps.
type Workflow struct {
	proto *model_pb.Workflow

	Steps []*Step

	stepById      map[uint32]*Step
	stepByName    map[string]*Step
	stepsByInput  map[uint32][]uint32
	branchTargets map[uint32][]BranchTarget
	resultStepIds []uint32
}

// BranchTarget is a conditional outbound edge. Branch is defined by the source
// step and TargetStepID is the dependency edge that binds it.
type BranchTarget struct {
	TargetStepID uint32
	Branch       *model_pb.Branch
}

// NewWorkflow validates and creates a new Workflow instance from the given model_pb.Workflow.
// NewWorkflow builds a Workflow from a proto whose steps all carry inline
// processor definitions. A step referencing a processor by id is an error —
// use NewWorkflowWithResolver (or NewWorkflowResolved) for those.
func NewWorkflow(wfProto *model_pb.Workflow) (*Workflow, error) {
	return newWorkflow(wfProto, nil)
}

// NewWorkflowWithResolver builds a Workflow, resolving processor_id references
// through resolve. The workflow proto is never modified: resolved definitions
// live only on the in-memory Step, so the stored configuration keeps the
// reference and never captures another team's secrets or a stale snapshot.
func NewWorkflowWithResolver(wfProto *model_pb.Workflow, resolve ProcessorResolver) (*Workflow, error) {
	return newWorkflow(wfProto, resolve)
}

func newWorkflow(wfProto *model_pb.Workflow, resolve ProcessorResolver) (*Workflow, error) {
	if wfProto.GetId() == "" {
		return nil, fmt.Errorf("workflow id is required")
	}
	if wfProto.GetName() == "" {
		return nil, fmt.Errorf("workflow name is required for id %s", wfProto.GetId())
	}

	// Add an entry step to the workflow. It always exists and has id 0.
	entryStep := &Step{
		proto: &model_pb.Step{
			Id:   entryStepId,
			Name: entryStepName,
		},
	}

	wf := &Workflow{
		Steps: []*Step{},
		stepById: map[uint32]*Step{
			entryStepId: entryStep,
		},
		stepByName: map[string]*Step{
			entryStepName: entryStep,
		},
		proto:         wfProto,
		stepsByInput:  make(map[uint32][]uint32),
		branchTargets: make(map[uint32][]BranchTarget),
		resultStepIds: wfProto.GetResultStepIds(),
	}

	hightestStepId := uint32(0)
	for _, stepProto := range wfProto.GetSteps() {
		step, err := newStep(stepProto, resolve)
		if err != nil {
			// %w, not %v: a permission denial raised while resolving a
			// processor reference carries a gRPC status that callers act on.
			// Flattening it to text would turn PermissionDenied into Unknown.
			return nil, fmt.Errorf("invalid step in workflow %s, err: %w", wfProto.GetName(), err)
		}
		wf.Steps = append(wf.Steps, step)

		if step.Id() > hightestStepId {
			hightestStepId = step.Id()
		}

		for _, stepId := range step.Inputs() {
			wf.stepsByInput[stepId] = append(wf.stepsByInput[stepId], step.Id())
		}
		if _, ok := wf.stepById[step.Id()]; ok {
			return nil, fmt.Errorf("duplicate step id %d in workflow %s", step.Id(), wfProto.GetName())
		}
		wf.stepById[step.Id()] = step

		if _, ok := wf.stepByName[step.Name()]; ok {
			return nil, fmt.Errorf("duplicate step name %s in workflow %s", step.Name(), wfProto.GetName())
		}
		wf.stepByName[step.Name()] = step
	}

	for _, target := range wf.Steps {
		for _, dependency := range target.Dependencies() {
			source, err := wf.StepById(dependency.GetStepId())
			if err != nil {
				continue // Validate reports missing dependencies with workflow context.
			}
			definitions := make(map[string]*model_pb.Branch, len(source.Branches()))
			for _, branch := range source.Branches() {
				definitions[strings.ToLower(strings.TrimSpace(branch.GetName()))] = branch
			}
			for _, name := range dependency.GetBranches() {
				if branch := definitions[strings.ToLower(strings.TrimSpace(name))]; branch != nil {
					wf.branchTargets[source.Id()] = append(wf.branchTargets[source.Id()], BranchTarget{
						TargetStepID: target.Id(),
						Branch:       branch,
					})
				}
			}
		}
	}

	if len(wf.resultStepIds) == 0 {
		wf.resultStepIds = []uint32{hightestStepId}
	}

	return wf, nil
}

// Id returns the workflow id.
func (w *Workflow) Id() string {
	return w.proto.GetId()
}

// Name returns the workflow name.
func (w *Workflow) Name() string {
	return w.proto.GetName()
}

// Description returns a human readable workflow description.
func (w *Workflow) Description() string {
	return w.proto.GetDescription()
}

// StepById returns a step by id.
func (w *Workflow) StepById(id uint32) (*Step, error) {
	if step, ok := w.stepById[id]; ok {
		return step, nil
	}
	return nil, ErrNotFound
}

// StepByName returns a step by name.
func (w *Workflow) StepByName(name string) (*Step, error) {
	if step, ok := w.stepByName[name]; ok {
		return step, nil
	}
	return nil, ErrNotFound
}

// StepsById returns a map of step ids to steps.
func (w *Workflow) StepsById() map[uint32]*Step {
	return w.stepById
}

// StepsByInput returns step dependencies keyed by input id.
func (w *Workflow) StepsByInput(inputId uint32) ([]uint32, error) {
	if steps, ok := w.stepsByInput[inputId]; ok {
		return steps, nil
	}
	return nil, ErrNotFound
}

// BranchTargetsByInput returns conditional routes emitted by inputId. The
// returned catalog is derived from downstream typed dependencies.
func (w *Workflow) BranchTargetsByInput(inputId uint32) []BranchTarget {
	return w.branchTargets[inputId]
}

// HasBranchesFrom reports whether inputId selects one conditional target.
func (w *Workflow) HasBranchesFrom(inputId uint32) bool {
	return len(w.branchTargets[inputId]) > 0
}

// ResultStepIds returns the ids of the result steps.
func (w *Workflow) ResultStepIds() []uint32 {
	return w.resultStepIds
}

// IsDurable returns whether this workflow should use durable (database-backed) storage.
func (w *Workflow) IsDurable() bool {
	return w.proto.GetIsDurable()
}

// Proto returns the underlying model_pb.Workflow.
func (w *Workflow) Proto() *model_pb.Workflow {
	return w.proto
}
