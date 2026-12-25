// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/wolveflake/wolveflow/go/common/auth"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func TestCreateTrigger_MaterializesTextSecret(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		secretStore:  &mockTriggerSecretClient{},
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: service.log}

	resp, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-1",
			Name:      "Webhook",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-token"},
					},
				},
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resp.GetTrigger())

	sv := resp.GetTrigger().GetWebhookConfig().GetSecret()
	require.NotNil(t, sv)
	require.NotNil(t, sv.GetK8SSecretRef(), "expected materialized k8s secret reference")
	assert.Equal(t, "wf-trigger-trigger-1", sv.GetK8SSecretRef().GetName())
	assert.Equal(t, "webhook_secret", sv.GetK8SSecretRef().GetKey())
	assert.Empty(t, sv.GetText(), "plaintext should not be persisted")
}

type mockTriggerSecretClient struct{}

func (m *mockTriggerSecretClient) UpsertSecret(_ context.Context, in *services_pb.UpsertSecretRequest, _ ...grpc.CallOption) (*services_pb.UpsertSecretResponse, error) {
	return &services_pb.UpsertSecretResponse{
		Ref: &common_pb.K8SSecretRef{
			Name:      in.GetName(),
			Key:       in.GetKey(),
			Namespace: "wolveflow",
		},
	}, nil
}

func (m *mockTriggerSecretClient) ResolveSecret(_ context.Context, _ *services_pb.ResolveSecretRequest, _ ...grpc.CallOption) (*services_pb.ResolveSecretResponse, error) {
	return &services_pb.ResolveSecretResponse{}, nil
}

func (m *mockTriggerSecretClient) ListSecrets(_ context.Context, _ *services_pb.ListSecretsRequest, _ ...grpc.CallOption) (*services_pb.ListSecretsResponse, error) {
	return &services_pb.ListSecretsResponse{}, nil
}

func (m *mockTriggerSecretClient) DeleteSecret(_ context.Context, _ *services_pb.DeleteSecretRequest, _ ...grpc.CallOption) (*services_pb.DeleteSecretResponse, error) {
	return &services_pb.DeleteSecretResponse{}, nil
}

func (m *mockTriggerSecretClient) DeleteSecretKey(_ context.Context, _ *services_pb.DeleteSecretKeyRequest, _ ...grpc.CallOption) (*services_pb.DeleteSecretKeyResponse, error) {
	return &services_pb.DeleteSecretKeyResponse{}, nil
}
