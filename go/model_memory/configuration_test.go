// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"github.com/wolveflake/wolveflow/go/common/auth"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func TestConfiguration_SetWorkflowConfiguration(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	cfg := &model_pb.Workflow{Id: "config1"}
	_, err := c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
}

func TestConfiguration_SetWorkflowConfiguration_RequiresAdminRole(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: &model_pb.Workflow{Id: "config1"},
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied, got: %v", err)
	}
}

func TestConfiguration_SetWorkflowConfiguration_NilConfig(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: nil})
	if err == nil {
		t.Error("Expected error for nil workflow configuration")
	}
	if !strings.Contains(err.Error(), "workflow configuration cannot be nil") {
		t.Errorf("Expected error message about nil workflow configuration, got: %v", err)
	}
}

func TestConfiguration_SetWorkflowConfiguration_EmptyId(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	cfg := &model_pb.Workflow{Id: ""}
	_, err := c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg})
	if err == nil {
		t.Error("Expected error for empty workflow configuration id")
	}
	if !strings.Contains(err.Error(), "workflow configuration id cannot be empty") {
		t.Errorf("Expected error message about empty workflow configuration id, got: %v", err)
	}
}

func TestConfiguration_GetWorkflowConfiguration(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	cfg := &model_pb.Workflow{Id: "config1"}
	c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg})

	resp, err := c.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: "config1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.WorkflowCfg.Id != "config1" {
		t.Errorf("Expected workflow config id 'config1', got: %s", resp.WorkflowCfg.Id)
	}
}

func TestConfiguration_GetWorkflowConfiguration_NotFound(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := c.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: "nonexistent"})
	if err == nil {
		t.Error("Expected error for non-existent workflow configuration")
	}
	if !strings.Contains(err.Error(), "workflow configuration not found") {
		t.Errorf("Expected error message about workflow configuration not found, got: %v", err)
	}
}

func TestConfiguration_GetWorkflowConfiguration_EmptyId(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := c.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: ""})
	if err == nil {
		t.Error("Expected error for empty workflow config id")
	}
	if !strings.Contains(err.Error(), "workflow config id cannot be empty") {
		t.Errorf("Expected error message about empty workflow config id, got: %v", err)
	}
}

func TestConfiguration_UpdateWorkflowConfiguration(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	cfg1 := &model_pb.Workflow{Id: "config1"}
	c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg1})

	cfg2 := &model_pb.Workflow{Id: "config1"}
	c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg2})

	resp, err := c.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: "config1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.WorkflowCfg.Id != "config1" {
		t.Errorf("Expected workflow config id 'config1', got: %s", resp.WorkflowCfg.Id)
	}
}

func TestConfiguration_Concurrent(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")
	done := make(chan bool)

	for i := 0; i < 10; i++ {
		go func(idx int) {
			cfg := &model_pb.Workflow{Id: fmt.Sprintf("config%d", idx+1)}
			if _, err := c.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: cfg}); err != nil {
				t.Errorf("Failed to set workflow configuration: %v", err)
			}
			done <- true
		}(i)
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("config%d", i+1)
		if _, err := c.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{WorkflowCfgId: id}); err != nil {
			t.Errorf("Failed to get workflow configuration %s: %v", id, err)
		}
	}
}

func TestCreateProcessor_TextSecretsRequireSecretService(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContext("test-org", "test-user")

	processor := &model_pb.Processor{
		Id: "processor-1",
		SecretConfigurationValues: map[string]*common_pb.SecretValue{
			"api_token": {
				Source: &common_pb.SecretValue_Text{Text: "plaintext-token"},
			},
		},
	}

	_, err := c.CreateProcessor(ctx, &services_pb.CreateProcessorRequest{Processor: processor})
	if err == nil {
		t.Fatal("expected error when secret service client is missing")
	}
	if !strings.Contains(err.Error(), "secret service client is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreateProcessor_MaterializesTextSecrets(t *testing.T) {
	c := NewConfigurationStore()
	c.SetSecretClient(&mockSecretClient{})
	ctx := auth.TestContext("test-org", "test-user")

	processor := &model_pb.Processor{
		Id: "processor-1",
		SecretConfigurationValues: map[string]*common_pb.SecretValue{
			"api_token": {
				Source: &common_pb.SecretValue_Text{Text: "plaintext-token"},
			},
		},
	}

	resp, err := c.CreateProcessor(ctx, &services_pb.CreateProcessorRequest{Processor: processor})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	sv := resp.GetProcessor().GetSecretConfigurationValues()["api_token"]
	if sv == nil || sv.GetK8SSecretRef() == nil {
		t.Fatalf("expected k8s secret ref, got: %+v", sv)
	}
	if sv.GetK8SSecretRef().GetName() == "" || sv.GetK8SSecretRef().GetKey() == "" {
		t.Fatalf("expected non-empty k8s secret ref: %+v", sv.GetK8SSecretRef())
	}
	if sv.GetText() != "" {
		t.Fatalf("plaintext should not be persisted: %+v", sv)
	}
}

func TestCreateProcessor_RequiresAdminRole(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := c.CreateProcessor(ctx, &services_pb.CreateProcessorRequest{
		Processor: &model_pb.Processor{Id: "processor-1"},
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied, got: %v", err)
	}
}

func TestConfiguration_SetConfig_RequiresAdminRole(t *testing.T) {
	c := NewConfigurationStore()
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := c.SetConfig(ctx, &services_pb.SetConfigRequest{
		Config: &configs_pb.Config{
			Workflows: []*model_pb.Workflow{{Id: "config1"}},
		},
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("expected PermissionDenied, got: %v", err)
	}
}

type mockSecretClient struct{}

func (m *mockSecretClient) UpsertSecret(ctx context.Context, in *services_pb.UpsertSecretRequest, opts ...grpc.CallOption) (*services_pb.UpsertSecretResponse, error) {
	return &services_pb.UpsertSecretResponse{
		Ref: &common_pb.K8SSecretRef{
			Name:      in.GetName(),
			Key:       in.GetKey(),
			Namespace: "wolveflow",
		},
	}, nil
}

func (m *mockSecretClient) ResolveSecret(context.Context, *services_pb.ResolveSecretRequest, ...grpc.CallOption) (*services_pb.ResolveSecretResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockSecretClient) DeleteSecret(context.Context, *services_pb.DeleteSecretRequest, ...grpc.CallOption) (*services_pb.DeleteSecretResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockSecretClient) DeleteSecretKey(context.Context, *services_pb.DeleteSecretKeyRequest, ...grpc.CallOption) (*services_pb.DeleteSecretKeyResponse, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockSecretClient) ListSecrets(context.Context, *services_pb.ListSecretsRequest, ...grpc.CallOption) (*services_pb.ListSecretsResponse, error) {
	return nil, fmt.Errorf("not implemented")
}
