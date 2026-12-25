// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"fmt"
	"strings"

	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// orgWorkflowsLocked returns all workflow configs for the given org.
// Caller must hold c.mu (read or write).
func (c *ConfigurationStore) orgWorkflowsLocked(orgID string) []*model_pb.Workflow {
	prefix := orgID + "/"
	out := make([]*model_pb.Workflow, 0, len(c.configs))
	for k, w := range c.configs {
		if strings.HasPrefix(k, prefix) {
			out = append(out, w)
		}
	}
	return out
}

// orgTriggersLocked returns all triggers for the given org.
// Caller must hold c.mu (read or write).
func (c *ConfigurationStore) orgTriggersLocked(orgID string) []*triggers_pb.Trigger {
	prefix := orgID + "/"
	out := make([]*triggers_pb.Trigger, 0, len(c.triggers))
	for k, t := range c.triggers {
		if strings.HasPrefix(k, prefix) {
			out = append(out, t)
		}
	}
	return out
}

// workflowReferences gathers triggers and other workflows that reference workflowCfgID.
func workflowReferences(workflows []*model_pb.Workflow, triggers []*triggers_pb.Trigger, workflowCfgID string) []configs.Reference {
	refs := configs.TriggersReferencingWorkflow(triggers, workflowCfgID)
	refs = append(refs, configs.WorkflowsReferencingSubWorkflow(workflows, workflowCfgID)...)
	return refs
}

// formatRefsError builds a user-facing error message naming the entity that
// cannot be deleted and listing up to maxNames inbound references.
func formatRefsError(kind, id string, refs []configs.Reference) string {
	const maxNames = 3
	parts := make([]string, 0, len(refs))
	for i, r := range refs {
		if i >= maxNames {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %q", r.Kind, r.Name))
	}
	suffix := ""
	if len(refs) > maxNames {
		suffix = fmt.Sprintf(" (and %d more)", len(refs)-maxNames)
	}
	return fmt.Sprintf("cannot delete %s %q: still referenced by %s%s", kind, id, strings.Join(parts, ", "), suffix)
}
