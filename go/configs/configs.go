// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"context"
	"fmt"

	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
)

// Configs holds the entire configuration including workflows.
type Configs struct {
	ctx          context.Context
	configsProto *configs_pb.Config

	workflowByName map[string]*Workflow
}

func NewConfigs(ctx context.Context, configsProto *configs_pb.Config) (*Configs, error) {
	if configsProto == nil {
		return nil, fmt.Errorf("empty configuration")
	}

	cfg := &Configs{
		ctx:            ctx,
		configsProto:   configsProto,
		workflowByName: make(map[string]*Workflow),
	}

	workflows := configsProto.GetWorkflows()
	if workflows == nil || len(workflows) == 0 {
		return nil, fmt.Errorf("no workflows defined in configuration")
	}

	for _, wfProto := range workflows {
		wf, err := NewWorkflow(wfProto)
		if err != nil {
			return nil, fmt.Errorf("invalid workflow: %v", err)
		}
		if _, exists := cfg.workflowByName[wfProto.GetName()]; exists {
			return nil, fmt.Errorf("duplicate workflow name: %s", wfProto.GetName())
		}
		cfg.workflowByName[wfProto.GetName()] = wf

		// perform cross-step validation
		if err := Validate(wf); err != nil {
			return nil, fmt.Errorf("workflow validation failed for %s: %v", wf.Name(), err)
		}
	}

	return cfg, nil
}

// Proto returns the underlying configs_pb.Config instance.
func (c *Configs) Proto() *configs_pb.Config {
	return c.configsProto
}

// WorkflowByName returns a workflow by name.
func (c *Configs) WorkflowByName(name string) (*Workflow, error) {
	if wf, ok := c.workflowByName[name]; ok {
		return wf, nil
	}
	return nil, ErrNotFound
}

// WorkflowNames returns a slice of all workflow names.
func (c *Configs) WorkflowNames() []string {
	names := make([]string, 0, len(c.workflowByName))
	for name := range c.workflowByName {
		names = append(names, name)
	}
	return names
}
