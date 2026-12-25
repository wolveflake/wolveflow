// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// captureFrontendClient records the context passed to Trigger so tests can
// inspect the metadata attached by the cron execution path.
type captureFrontendClient struct {
	services_pb.FrontendServiceClient
	gotCtx context.Context
}

func (c *captureFrontendClient) Trigger(ctx context.Context, in *services_pb.TriggerWorkflowRequest, opts ...grpc.CallOption) (*services_pb.TriggerWorkflowResponse, error) {
	c.gotCtx = ctx
	return &services_pb.TriggerWorkflowResponse{WorkflowId: "wf-1"}, nil
}

func TestExecuteCronTrigger_AttachesTenantMetadata(t *testing.T) {
	client := &captureFrontendClient{}
	svc := &TriggerService{
		log:      testLogger(),
		executor: NewTriggerExecutor(client, nil, nil, testLogger()),
	}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trig-cron-tenant",
		Name:      "cron-with-tenant",
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1", UserId: "user-1"},
		Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-cfg"},
	}

	require.NoError(t, svc.executeCronTrigger(context.Background(), trigger))
	require.NotNil(t, client.gotCtx)

	md, ok := metadata.FromIncomingContext(client.gotCtx)
	require.True(t, ok, "expected incoming metadata on the trigger context")
	assert.Equal(t, []string{"org-1"}, md.Get(auth.HeaderOrgID))
	assert.Equal(t, []string{"user-1"}, md.Get(auth.HeaderUserID))
}

func TestExecuteCronTrigger_NoTenantLeavesContextUntouched(t *testing.T) {
	client := &captureFrontendClient{}
	svc := &TriggerService{
		log:      testLogger(),
		executor: NewTriggerExecutor(client, nil, nil, testLogger()),
	}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trig-cron-no-tenant",
		Name:      "cron-without-tenant",
		Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-cfg"},
	}

	require.NoError(t, svc.executeCronTrigger(context.Background(), trigger))
	require.NotNil(t, client.gotCtx)

	_, ok := metadata.FromIncomingContext(client.gotCtx)
	assert.False(t, ok, "no tenant on trigger should add no metadata")
}
