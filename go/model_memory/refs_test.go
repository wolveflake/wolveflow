// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"github.com/wolveflake/wolveflow/go/common/auth"
	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func seedConfig(t *testing.T, c *ConfigurationStore, cfg *configs_pb.Config) {
	t.Helper()
	ctx := auth.TestContext("test-org", "test-user")
	if _, err := c.SetConfig(ctx, &services_pb.SetConfigRequest{Config: cfg}); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
}

func TestDeleteProcessor_BlockedByWorkflowReference(t *testing.T) {
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Processors: []*model_pb.Processor{{Id: "proc1"}},
		Workflows: []*model_pb.Workflow{{
			Id:   "wf1",
			Name: "My Workflow",
			Steps: []*model_pb.Step{{
				Id:           1,
				Name:         "step1",
				ProcessorRef: &model_pb.Step_ProcessorId{ProcessorId: "proc1"},
			}},
		}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	_, err := c.DeleteProcessor(ctx, &services_pb.DeleteProcessorRequest{ProcessorId: "proc1"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition, got: %v", err)
	}
	if !strings.Contains(err.Error(), "My Workflow") {
		t.Errorf("error should name referencing workflow, got: %v", err)
	}
}

func TestDeleteProcessor_AllowedWhenNoReference(t *testing.T) {
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Processors: []*model_pb.Processor{{Id: "proc1"}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	if _, err := c.DeleteProcessor(ctx, &services_pb.DeleteProcessorRequest{ProcessorId: "proc1"}); err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
}

func TestDeleteProcessor_InlineProcessorDoesNotBlock(t *testing.T) {
	// A workflow step that uses an inline `processor` definition (not processor_id)
	// must NOT block deletion of an unrelated processor with a similar id.
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Processors: []*model_pb.Processor{{Id: "proc1"}},
		Workflows: []*model_pb.Workflow{{
			Id: "wf1",
			Steps: []*model_pb.Step{{
				Id:           1,
				Name:         "step1",
				ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{Id: "proc1"}},
			}},
		}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	if _, err := c.DeleteProcessor(ctx, &services_pb.DeleteProcessorRequest{ProcessorId: "proc1"}); err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
}

func TestDeleteWorkflowConfiguration_BlockedByTrigger(t *testing.T) {
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Workflows: []*model_pb.Workflow{{Id: "wf1", Name: "My Workflow"}},
		Triggers: []*triggers_pb.Trigger{{
			TriggerId: "trig1",
			Name:      "Daily Cron",
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf1"},
		}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	_, err := c.DeleteWorkflowConfiguration(ctx, &services_pb.DeleteWorkflowConfigurationRequest{WorkflowCfgId: "wf1"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Daily Cron") {
		t.Errorf("error should name referencing trigger, got: %v", err)
	}
}

func TestDeleteWorkflowConfiguration_BlockedBySubWorkflow(t *testing.T) {
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Workflows: []*model_pb.Workflow{
			{Id: "wf-child", Name: "Child"},
			{
				Id:   "wf-parent",
				Name: "Parent",
				Steps: []*model_pb.Step{{
					Id:          1,
					Name:        "step1",
					SubWorkflow: &model_pb.Step_WorkflowCfgId{WorkflowCfgId: "wf-child"},
				}},
			},
		},
	})

	ctx := auth.TestContext("test-org", "test-user")
	_, err := c.DeleteWorkflowConfiguration(ctx, &services_pb.DeleteWorkflowConfigurationRequest{WorkflowCfgId: "wf-child"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Parent") {
		t.Errorf("error should name referencing parent workflow, got: %v", err)
	}
}

func TestDeleteWorkflowConfiguration_SelfReferenceAllowed(t *testing.T) {
	// A workflow that references itself via sub_workflow shouldn't block its own deletion.
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Workflows: []*model_pb.Workflow{{
			Id:   "wf1",
			Name: "Self",
			Steps: []*model_pb.Step{{
				Id:          1,
				SubWorkflow: &model_pb.Step_WorkflowCfgId{WorkflowCfgId: "wf1"},
			}},
		}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	if _, err := c.DeleteWorkflowConfiguration(ctx, &services_pb.DeleteWorkflowConfigurationRequest{WorkflowCfgId: "wf1"}); err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
}

func TestDeleteWorkflowConfiguration_AllowedWhenUnreferenced(t *testing.T) {
	c := NewConfigurationStore()
	seedConfig(t, c, &configs_pb.Config{
		Workflows: []*model_pb.Workflow{{Id: "wf1"}},
	})

	ctx := auth.TestContext("test-org", "test-user")
	if _, err := c.DeleteWorkflowConfiguration(ctx, &services_pb.DeleteWorkflowConfigurationRequest{WorkflowCfgId: "wf1"}); err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
}
