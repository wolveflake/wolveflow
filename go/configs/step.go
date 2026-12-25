// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"fmt"
	"strings"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// ProcessorResolver fetches a processor definition by id while a workflow is
// being built. It exists so that a step referencing a processor by id can be
// resolved into the in-memory Workflow *without* writing the definition back
// into the workflow proto.
//
// That distinction is the whole point. Inlining a referenced processor into the
// proto meant the caller's stored configuration ended up holding another team's
// resolved secrets, and holding them frozen — a later edit to the processor
// never reached workflows that had already inlined it.
type ProcessorResolver func(processorID string) (*model_pb.Processor, error)

// Step represents a single step in a workflow.
type Step struct {
	proto       *model_pb.Step
	processorID string
	Processor   *Processor
}

// newStep validates and creates a new Step instance from the given model_pb.Step.
//
// resolve may be nil, in which case a step referencing a processor by id is an
// error. Callers that can reach the configuration store should build the
// workflow through NewWorkflowResolved so references resolve.
func newStep(step *model_pb.Step, resolve ProcessorResolver) (*Step, error) {
	if step.GetId() == 0 {
		return nil, fmt.Errorf("step id is required")
	}

	if step.GetName() == "" {
		return nil, fmt.Errorf("step name is required for id %d", step.GetId())
	}

	// Check if step has a sub_workflow defined (either workflow_cfg_id or workflow_cfg)
	hasSubWorkflow := step.GetWorkflowCfgId() != "" || step.GetWorkflowCfg() != nil

	// Extract processor from oneof field
	var processorProto *model_pb.Processor
	var processorID string
	switch ref := step.GetProcessorRef().(type) {
	case *model_pb.Step_Processor:
		processorProto = ref.Processor
	case *model_pb.Step_ProcessorId:
		if ref.ProcessorId == "" {
			return nil, fmt.Errorf("processor_id is empty for step id %d", step.GetId())
		}
		if resolve == nil {
			return nil, fmt.Errorf("processor_id %q cannot be resolved for step id %d: no configuration store available", ref.ProcessorId, step.GetId())
		}
		resolved, err := resolve(ref.ProcessorId)
		if err != nil {
			return nil, err
		}
		if resolved == nil {
			return nil, fmt.Errorf("processor %q not found for step id %d", ref.ProcessorId, step.GetId())
		}
		processorProto = resolved
		processorID = ref.ProcessorId
	case nil:
		// processor_ref is optional when sub_workflow is defined
		if !hasSubWorkflow {
			return nil, fmt.Errorf("processor is required for step id %d (unless sub_workflow is defined)", step.GetId())
		}
		// processor is nil, but sub_workflow is defined - this is valid
	default:
		return nil, fmt.Errorf("unknown processor_ref type for step id %d", step.GetId())
	}

	// Only create processor if we have a processor proto
	var proc *Processor
	if processorProto != nil {
		var err error
		proc, err = newProcessor(processorProto)
		if err != nil {
			return nil, fmt.Errorf("invalid processor for step id %d: %v", step.GetId(), err)
		}
	}

	return &Step{
		proto:       step,
		processorID: processorID,
		Processor:   proc,
	}, nil
}

// ProcessorID returns the id this step referenced, or "" when the step carried
// an inline processor definition instead.
func (s *Step) ProcessorID() string {
	return s.processorID
}

// Id returns the step id.
func (s *Step) Id() uint32 {
	return s.proto.GetId()
}

// Name returns the step name.
func (s *Step) Name() string {
	return s.proto.GetName()
}

// Inputs returns the canonical list of step IDs that this step depends on.
// Legacy inputs and typed dependencies are mutually exclusive by validation.
func (s *Step) Inputs() []uint32 {
	if len(s.proto.GetDependencies()) > 0 {
		inputs := make([]uint32, 0, len(s.proto.GetDependencies()))
		for _, dependency := range s.proto.GetDependencies() {
			inputs = append(inputs, dependency.GetStepId())
		}
		return inputs
	}
	return s.proto.GetInputs()
}

// Dependencies returns the typed inbound dependency edges.
func (s *Step) Dependencies() []*model_pb.StepDependency {
	return s.proto.GetDependencies()
}

// Branches returns the named outcomes owned by this step's processor. The
// step-level field remains as a compatibility fallback for inline workflows.
func (s *Step) Branches() []*model_pb.Branch {
	if s.Processor != nil {
		if config := s.Processor.ConfigurationValues(); config != nil {
			if routes := config.GetFields()["routes"].GetListValue(); routes != nil {
				branches := make([]*model_pb.Branch, 0, len(routes.GetValues())+1)
				hasContinue := false
				for _, value := range routes.GetValues() {
					route := value.GetStructValue()
					if route == nil {
						continue
					}
					name := strings.TrimSpace(route.GetFields()["name"].GetStringValue())
					if name == "" {
						branches = append(branches, &model_pb.Branch{})
						continue
					}
					description := strings.TrimSpace(route.GetFields()["description"].GetStringValue())
					branches = append(branches, &model_pb.Branch{Name: name, Description: description})
					hasContinue = hasContinue || strings.EqualFold(name, "continue")
				}
				if len(branches) > 0 && !hasContinue {
					branches = append(branches, &model_pb.Branch{Name: "continue", Description: "Use when no specialized branch applies."})
				}
				if len(branches) > 0 {
					return branches
				}
			}
		}
	}
	return s.proto.GetBranches()
}

// HasLegacyInputs reports whether this step uses the legacy numeric input list.
func (s *Step) HasLegacyInputs() bool {
	return len(s.proto.GetInputs()) > 0
}

// HasDependencies reports whether this step uses typed inbound edges.
func (s *Step) HasDependencies() bool {
	return len(s.proto.GetDependencies()) > 0
}

// DependencyFrom returns this step's typed dependency from sourceStepID.
func (s *Step) DependencyFrom(sourceStepID uint32) *model_pb.StepDependency {
	for _, dependency := range s.proto.GetDependencies() {
		if dependency.GetStepId() == sourceStepID {
			return dependency
		}
	}
	return nil
}

// Proto returns the underlying model_pb.Step instance.
func (s *Step) Proto() *model_pb.Step {
	return s.proto
}

// HasProcessor returns true if the step has a processor defined.
func (s *Step) HasProcessor() bool {
	return s.Processor != nil
}

// InputMappings returns the input mappings for this step (dst -> src).
func (s *Step) InputMappings() map[string]string {
	return s.proto.GetInputMappings()
}

// OnFailure returns the step's failure policy, or nil when unset (which
// means the default FAILURE_ACTION_FAIL behavior).
func (s *Step) OnFailure() *model_pb.FailurePolicy {
	return s.proto.GetOnFailure()
}

// FailureAction returns the effective failure action for this step.
func (s *Step) FailureAction() model_pb.FailurePolicy_Action {
	return s.proto.GetOnFailure().GetAction()
}

// MinReadyInputs returns the quorum threshold for fan-in activation, or 0
// when the step waits for all inputs (the default).
func (s *Step) MinReadyInputs() uint32 {
	return s.proto.GetMinReadyInputs()
}

// NewStep is an exported wrapper around newStep for use in tests from other packages.
// Steps referencing a processor by id are rejected; use NewStepWithResolver.
func NewStep(step *model_pb.Step) (*Step, error) {
	return newStep(step, nil)
}

// NewStepWithResolver builds a Step, resolving a processor_id reference through
// resolve rather than requiring an inline definition.
func NewStepWithResolver(step *model_pb.Step, resolve ProcessorResolver) (*Step, error) {
	return newStep(step, resolve)
}

// InputSchema returns the input schema from the step's processor, or nil if
// no processor or no schema is defined.
func (s *Step) InputSchema() map[string]*model_pb.FieldSchema {
	if s.Processor == nil {
		return nil
	}
	return s.Processor.InputSchema()
}

// OutputSchema returns the output schema from the step's processor, or nil if
// no processor or no schema is defined.
func (s *Step) OutputSchema() map[string]*model_pb.FieldSchema {
	if s.Processor == nil {
		return nil
	}
	return s.Processor.OutputSchema()
}

// HasSubWorkflow returns true if the step has a sub_workflow defined (either workflow_cfg_id or workflow_cfg).
func (s *Step) HasSubWorkflow() bool {
	return s.proto.GetWorkflowCfgId() != "" || s.proto.GetWorkflowCfg() != nil
}
