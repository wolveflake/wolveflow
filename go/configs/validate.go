// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"fmt"
	"sort"
	"strings"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

func Validate(wf *Workflow) error {
	steps := wf.Steps

	usedSteps := make(map[uint32]bool)
	allSteps := make(map[uint32]bool)
	seenNames := make(map[string]uint32)
	for _, step := range steps {
		inputs := step.Inputs()

		if _, exists := allSteps[step.Id()]; exists {
			return fmt.Errorf("step id %d in %s workflow is not unique", step.Id(), wf.Name())
		}
		allSteps[step.Id()] = true

		if prevId, exists := seenNames[step.Name()]; exists {
			return fmt.Errorf("step name %q in %s workflow is not unique (used by step %d)", step.Name(), wf.Name(), prevId)
		}
		seenNames[step.Name()] = step.Id()

		// Validate input mappings
		if err := validateInputMappings(step, wf); err != nil {
			return err
		}

		if err := validateDependencies(step, wf); err != nil {
			return err
		}

		if err := validateFailurePolicy(step, wf); err != nil {
			return err
		}

		if err := validateQuorum(step, wf); err != nil {
			return err
		}

		// all steps except step 0 must have inputs.
		if len(inputs) == 0 && step.Id() != 0 {
			return fmt.Errorf("step %d in %s workflow must have at least one input", step.Id(), wf.Name())
		}

		// the first step must have input 0
		if step.Id() == 1 {
			if len(inputs) != 1 || inputs[0] != 0 {
				return fmt.Errorf("first step in %s workflow must have single input 0", wf.Name())
			}
		}

		for _, input := range inputs {
			stepId := step.Id()
			// check that all inputs refer to existing steps
			if _, err := wf.StepById(input); err != nil {
				return fmt.Errorf("step %d input %d in %s workflow refers to non-existing step, err: %v", stepId, input, wf.Name(), err)
			}

			if input >= stepId {
				return fmt.Errorf("step %d input %d in %s workflow refers to future step", stepId, input, wf.Name())
			}

			usedSteps[input] = true
		}
	}

	// Count how many actual steps (not step 0) are used as inputs
	usedStepCount := 0
	for stepId := range usedSteps {
		if stepId != 0 {
			usedStepCount++
		}
	}

	// Ensure at least one step is not used as input (terminal step)
	// usedStepCount should be less than len(allSteps) to have terminal steps
	if usedStepCount >= len(allSteps) {
		return fmt.Errorf("workflow %s has no terminal steps (all steps are used as inputs)", wf.Name())
	}

	// check that last step output is used as input by no other step (i.e. it's the final step)
	lastStepId := uint32(0)
	for stepId := range allSteps {
		if stepId > lastStepId {
			lastStepId = stepId
		}
	}
	if _, isUsed := usedSteps[lastStepId]; isUsed {
		return fmt.Errorf("last step %d in %s workflow output is used as input by another step, it must be the final step", lastStepId, wf.Name())
	}

	if err := validateBranchSources(wf); err != nil {
		return err
	}
	if err := validateExclusiveBranchFanIn(wf); err != nil {
		return err
	}
	return nil
}

func validateQuorum(step *Step, wf *Workflow) error {
	minReady := step.MinReadyInputs()
	if minReady == 0 {
		return nil
	}
	if int(minReady) > len(step.Inputs()) {
		return fmt.Errorf("step %d in %s workflow sets min_ready_inputs=%d but has only %d inputs",
			step.Id(), wf.Name(), minReady, len(step.Inputs()))
	}
	for _, dependency := range step.Dependencies() {
		if len(dependency.GetBranches()) > 0 {
			return fmt.Errorf("step %d in %s workflow cannot combine min_ready_inputs with branch-gated dependencies",
				step.Id(), wf.Name())
		}
	}
	return nil
}

func validateFailurePolicy(step *Step, wf *Workflow) error {
	policy := step.OnFailure()
	if policy == nil {
		return nil
	}
	switch policy.GetAction() {
	case model_pb.FailurePolicy_FAILURE_ACTION_FAIL, model_pb.FailurePolicy_FAILURE_ACTION_SKIP:
		if policy.GetDefaultOutput() != nil {
			return fmt.Errorf("step %d in %s workflow sets default_output but its failure action is not FAILURE_ACTION_DEFAULT_OUTPUT", step.Id(), wf.Name())
		}
	case model_pb.FailurePolicy_FAILURE_ACTION_DEFAULT_OUTPUT:
		if policy.GetDefaultOutput() == nil {
			return fmt.Errorf("step %d in %s workflow requires default_output for failure action FAILURE_ACTION_DEFAULT_OUTPUT", step.Id(), wf.Name())
		}
	default:
		return fmt.Errorf("step %d in %s workflow has unknown failure action %v", step.Id(), wf.Name(), policy.GetAction())
	}
	return nil
}

func validateDependencies(step *Step, wf *Workflow) error {
	if step.HasLegacyInputs() && step.HasDependencies() {
		return fmt.Errorf("step %d in %s workflow must use either inputs or dependencies, not both", step.Id(), wf.Name())
	}

	seenSources := make(map[uint32]struct{}, len(step.Dependencies()))
	for _, dependency := range step.Dependencies() {
		sourceID := dependency.GetStepId()
		if _, exists := seenSources[sourceID]; exists {
			return fmt.Errorf("step %d in %s workflow has duplicate dependency on step %d", step.Id(), wf.Name(), sourceID)
		}
		seenSources[sourceID] = struct{}{}
		if len(dependency.GetBranches()) == 0 {
			continue
		}
		if sourceID == 0 {
			return fmt.Errorf("step %d in %s workflow cannot conditionally depend on entry", step.Id(), wf.Name())
		}
		if !canReachAnyResultStep(wf, step.Id()) {
			return fmt.Errorf("conditional target step %d in %s workflow cannot reach a result step", step.Id(), wf.Name())
		}
		source, err := wf.StepById(sourceID)
		if err != nil {
			continue
		}
		defined := make(map[string]struct{}, len(source.Branches()))
		for _, branch := range source.Branches() {
			defined[strings.ToLower(strings.TrimSpace(branch.GetName()))] = struct{}{}
		}
		seenBranches := make(map[string]struct{}, len(dependency.GetBranches()))
		for _, branch := range dependency.GetBranches() {
			name := strings.ToLower(strings.TrimSpace(branch))
			if name == "" {
				return fmt.Errorf("step %d dependency on step %d in %s workflow has branch with empty name", step.Id(), sourceID, wf.Name())
			}
			if _, ok := defined[name]; !ok {
				return fmt.Errorf("step %d dependency on step %d in %s workflow references undefined branch %q", step.Id(), sourceID, wf.Name(), branch)
			}
			if _, duplicate := seenBranches[name]; duplicate {
				return fmt.Errorf("step %d dependency on step %d in %s workflow repeats branch %q", step.Id(), sourceID, wf.Name(), branch)
			}
			seenBranches[name] = struct{}{}
		}
	}
	return nil
}

func validateBranchSources(wf *Workflow) error {
	for _, source := range wf.Steps {
		definitions := source.Branches()
		routes := wf.BranchTargetsByInput(source.Id())
		if len(definitions) == 0 {
			continue
		}
		if !source.HasProcessor() {
			return fmt.Errorf("step %d in %s workflow has conditional dependents but no processor to select one", source.Id(), wf.Name())
		}
		if source.HasSubWorkflow() {
			return fmt.Errorf("step %d in %s workflow cannot select branches and define a sub-workflow; put the sub-workflow on a target step", source.Id(), wf.Name())
		}

		seenNames := make(map[string]struct{}, len(definitions))
		hasContinue := false
		for _, branch := range definitions {
			name := strings.TrimSpace(branch.GetName())
			normalizedName := strings.ToLower(name)
			if normalizedName == "" {
				return fmt.Errorf("step %d in %s workflow has branch with empty name", source.Id(), wf.Name())
			}
			if _, exists := seenNames[normalizedName]; exists {
				return fmt.Errorf("step %d in %s workflow has duplicate branch name %q", source.Id(), wf.Name(), name)
			}
			seenNames[normalizedName] = struct{}{}
			hasContinue = hasContinue || normalizedName == "continue"
		}
		if !hasContinue {
			return fmt.Errorf("step %d in %s workflow must define a continue branch", source.Id(), wf.Name())
		}
		mapped := make(map[string]int, len(routes))
		for _, route := range routes {
			mapped[strings.ToLower(strings.TrimSpace(route.Branch.GetName()))]++
		}
		for name := range seenNames {
			if mapped[name] == 0 {
				return fmt.Errorf("step %d branch %q in %s workflow is not connected to a target step", source.Id(), name, wf.Name())
			}
			if mapped[name] > 1 {
				return fmt.Errorf("step %d branch %q in %s workflow is connected to multiple target steps", source.Id(), name, wf.Name())
			}
		}

		consumers, _ := wf.StepsByInput(source.Id())
		for _, consumerID := range consumers {
			consumer, err := wf.StepById(consumerID)
			if err != nil {
				return err
			}
			dependency := consumer.DependencyFrom(source.Id())
			if dependency == nil || len(dependency.GetBranches()) == 0 {
				return fmt.Errorf("step %d in %s workflow selects branches but downstream step %d has an unconditional dependency on it", source.Id(), wf.Name(), consumerID)
			}
		}
	}
	return nil
}

func canReachAnyResultStep(wf *Workflow, startID uint32) bool {
	results := make(map[uint32]struct{}, len(wf.ResultStepIds()))
	for _, id := range wf.ResultStepIds() {
		results[id] = struct{}{}
	}
	seen := make(map[uint32]struct{})
	queue := []uint32{startID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if _, ok := results[id]; ok {
			return true
		}
		children, err := wf.StepsByInput(id)
		if err == nil {
			queue = append(queue, children...)
		}
	}
	return false
}

// validateExclusiveBranchFanIn rejects strict ALL dependencies that can never
// complete together. For each branching step, a target step defines one
// mutually-exclusive path. Multiple branch names that share a target belong to
// the same path. Existing fan-in within one path remains valid.
func validateExclusiveBranchFanIn(wf *Workflow) error {
	for _, router := range wf.Steps {
		routes := wf.BranchTargetsByInput(router.Id())
		if len(routes) == 0 {
			continue
		}

		origins := make(map[uint32]map[uint32]struct{})
		for _, route := range routes {
			targetID := route.TargetStepID
			if origins[targetID] == nil {
				origins[targetID] = map[uint32]struct{}{targetID: {}}
			}
		}

		steps := append([]*Step(nil), wf.Steps...)
		sort.Slice(steps, func(i, j int) bool { return steps[i].Id() < steps[j].Id() })
		for _, step := range steps {
			if step.Id() <= router.Id() {
				continue
			}
			if _, directTarget := origins[step.Id()]; directTarget {
				continue
			}

			var intersection map[uint32]struct{}
			for _, inputID := range step.Inputs() {
				inputOrigins := origins[inputID]
				if len(inputOrigins) == 0 {
					continue // independent input is active for every route
				}
				if intersection == nil {
					intersection = cloneStepSet(inputOrigins)
					continue
				}
				intersection = intersectStepSets(intersection, inputOrigins)
				if len(intersection) == 0 {
					return fmt.Errorf("step %d in %s workflow requires mutually exclusive paths from branching step %d", step.Id(), wf.Name(), router.Id())
				}
			}
			if len(intersection) > 0 {
				origins[step.Id()] = intersection
			}
		}
	}
	return nil
}

func cloneStepSet(src map[uint32]struct{}) map[uint32]struct{} {
	dst := make(map[uint32]struct{}, len(src))
	for id := range src {
		dst[id] = struct{}{}
	}
	return dst
}

func intersectStepSets(a, b map[uint32]struct{}) map[uint32]struct{} {
	out := make(map[uint32]struct{})
	for id := range a {
		if _, ok := b[id]; ok {
			out[id] = struct{}{}
		}
	}
	return out
}

// reservedDstFields are field names that cannot be used as input mapping destinations
// because they are part of the standard event payload structure.
var reservedDstFields = map[string]bool{
	"workflowId": true,
	"stepId":     true,
	"inputs":     true,
}

// validateInputMappings validates the input mappings for a step.
func validateInputMappings(step *Step, wf *Workflow) error {
	mappings := step.InputMappings()
	if len(mappings) == 0 {
		return nil
	}

	// Build a set of input step names for this step
	inputStepNames := make(map[string]bool)
	for _, inputId := range step.Inputs() {
		inputStep, err := wf.StepById(inputId)
		if err != nil {
			continue
		}
		inputStepNames[inputStep.Name()] = true
	}

	dstInputSchema := step.InputSchema()
	mappedDstFields := make(map[string]bool)

	for dst, src := range mappings {
		if src == "" {
			return fmt.Errorf("step %d in %s workflow has input mapping with empty src for dst %q", step.Id(), wf.Name(), dst)
		}
		if dst == "" {
			return fmt.Errorf("step %d in %s workflow has input mapping with empty dst", step.Id(), wf.Name())
		}

		// src must have at least two segments: step_name.path
		parts := strings.SplitN(src, ".", 2)
		if len(parts) < 2 || parts[1] == "" {
			return fmt.Errorf("step %d in %s workflow has input mapping src %q with fewer than 2 segments (need step_name.path)", step.Id(), wf.Name(), src)
		}

		srcStepName := parts[0]
		srcFieldName := parts[1]
		if !inputStepNames[srcStepName] {
			return fmt.Errorf("step %d in %s workflow has input mapping src %q referencing step %q which is not in its inputs", step.Id(), wf.Name(), src, srcStepName)
		}

		if reservedDstFields[dst] {
			return fmt.Errorf("step %d in %s workflow has input mapping dst %q which is a reserved field name", step.Id(), wf.Name(), dst)
		}

		// Schema validation: check field existence and type compatibility
		srcStep, err := wf.StepByName(srcStepName)
		if err != nil {
			continue
		}
		srcOutputSchema := srcStep.OutputSchema()

		// Only validate when both schemas are present
		if srcOutputSchema != nil && dstInputSchema != nil {
			// Check source field exists in output schema
			srcField, srcOk := srcOutputSchema[srcFieldName]
			if !srcOk {
				return fmt.Errorf("step %d in %s workflow has input mapping src %q referencing field %q which does not exist in step %q output schema",
					step.Id(), wf.Name(), src, srcFieldName, srcStepName)
			}

			// Check destination field exists in input schema
			dstField, dstOk := dstInputSchema[dst]
			if !dstOk {
				return fmt.Errorf("step %d in %s workflow has input mapping dst %q which does not exist in its input schema",
					step.Id(), wf.Name(), dst)
			}

			// Check type compatibility
			if srcField.GetType() != dstField.GetType() {
				return fmt.Errorf("step %d in %s workflow has input mapping %q -> %q with type mismatch: source type %q, destination type %q",
					step.Id(), wf.Name(), src, dst, srcField.GetType(), dstField.GetType())
			}
		}

		mappedDstFields[dst] = true
	}

	// Check that all required input fields have mappings
	if dstInputSchema != nil {
		for fieldName, fieldSchema := range dstInputSchema {
			if fieldSchema.GetRequired() && !mappedDstFields[fieldName] {
				return fmt.Errorf("step %d in %s workflow is missing required input mapping for field %q",
					step.Id(), wf.Name(), fieldName)
			}
		}
	}

	return nil
}
