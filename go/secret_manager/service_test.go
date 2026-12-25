// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret_manager

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/secret"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func TestResolveSecret_Text(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{})

	resp, err := svc.ResolveSecret(context.Background(), &services_pb.ResolveSecretRequest{
		Secret: &common_pb.SecretValue{
			Source: &common_pb.SecretValue_Text{Text: "plain-secret"},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "plain-secret", resp.GetValue())
}

func TestResolveSecret_Invalid(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{})

	_, err := svc.ResolveSecret(context.Background(), &services_pb.ResolveSecretRequest{
		Secret: &common_pb.SecretValue{
			Source: &common_pb.SecretValue_K8SSecretRef{K8SSecretRef: &common_pb.K8SSecretRef{}},
		},
	})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestUpsertSecret_Validation(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{})
	ctx := auth.TestContext("test-org", "test-user")

	_, err := svc.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
		Key:   "token",
		Value: "abc",
	})
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestUpsertSecret_MissingK8sClient(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{})
	ctx := auth.TestContext("test-org", "test-user")

	_, err := svc.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
		Name:      "wf-test-secret",
		Key:       "token",
		Value:     "abc",
		Namespace: "wolveflow",
	})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestUpsertSecret_RejectsCustomNamespaceOverride(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContext("test-org", "test-user")

	_, err := svc.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
		Name:      "wf-test-secret",
		Key:       "token",
		Value:     "abc",
		Namespace: "other-namespace",
	})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestUpsertSecret_RequiresAdminRole(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := svc.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
		Name:  "wf-test-secret",
		Key:   "token",
		Value: "abc",
	})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestListSecrets_RequiresAdminRole(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := svc.ListSecrets(ctx, &services_pb.ListSecretsRequest{})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestDeleteSecret_RequiresAdminRole(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	_, err := svc.DeleteSecret(ctx, &services_pb.DeleteSecretRequest{Name: "wf-test-secret"})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

// fakeK8sSecretServer serves a single secret at the managed name for org labelOrg,
// so ResolveSecret's org-ownership check can be exercised without a real cluster.
func fakeK8sSecretServer(t *testing.T, namespace, name, labelOrg, key, value string) *httptest.Server {
	t.Helper()
	wantPath := "/api/v1/namespaces/" + namespace + "/secrets/" + name
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != wantPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := map[string]any{
			"metadata": map[string]any{
				"name":      name,
				"namespace": namespace,
				"labels":    map[string]string{orgLabel: labelOrg},
			},
			"data": map[string]string{key: base64.StdEncoding.EncodeToString([]byte(value))},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func k8sRefRequest(name, key, namespace string) *services_pb.ResolveSecretRequest {
	return &services_pb.ResolveSecretRequest{
		Secret: &common_pb.SecretValue{
			Source: &common_pb.SecretValue_K8SSecretRef{
				K8SSecretRef: &common_pb.K8SSecretRef{Name: name, Key: key, Namespace: namespace},
			},
		},
	}
}

func TestResolveSecret_K8sRef_RequiresOrgIdentity(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})

	_, err := svc.ResolveSecret(context.Background(), k8sRefRequest("some-secret", "value", ""))
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestResolveSecret_K8sRef_RejectsPathTraversal(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContext("org-a", "user-a")

	_, err := svc.ResolveSecret(ctx, k8sRefRequest("../../../../../../etc", "passwd", ""))
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestResolveSecret_K8sRef_RejectsCustomNamespace(t *testing.T) {
	svc := NewSecretManagerService(secret.ResolverOptions{K8sNamespace: "wolveflow"})
	ctx := auth.TestContext("org-a", "user-a")

	_, err := svc.ResolveSecret(ctx, k8sRefRequest("some-secret", "value", "kube-system"))
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestResolveSecret_K8sRef_RejectsCrossOrg(t *testing.T) {
	name := "org-b-wf-processor-1"
	srv := fakeK8sSecretServer(t, "wolveflow", name, "org-b", "value", "victim-token")
	defer srv.Close()
	svc := NewSecretManagerService(secret.ResolverOptions{
		K8sNamespace:   "wolveflow",
		K8sAPIBaseURL:  srv.URL,
		K8sBearerToken: "sa-token",
		HTTPClient:     srv.Client(),
	})
	ctx := auth.TestContext("org-a", "user-a")

	_, err := svc.ResolveSecret(ctx, k8sRefRequest(name, "value", ""))
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestResolveSecret_K8sRef_AllowsOwnOrg(t *testing.T) {
	name := "org-a-wf-processor-1"
	srv := fakeK8sSecretServer(t, "wolveflow", name, "org-a", "value", "my-token")
	defer srv.Close()
	svc := NewSecretManagerService(secret.ResolverOptions{
		K8sNamespace:   "wolveflow",
		K8sAPIBaseURL:  srv.URL,
		K8sBearerToken: "sa-token",
		HTTPClient:     srv.Client(),
	})
	ctx := auth.TestContext("org-a", "user-a")

	resp, err := svc.ResolveSecret(ctx, k8sRefRequest(name, "value", ""))
	require.NoError(t, err)
	assert.Equal(t, "my-token", resp.GetValue())
}

func TestUpsertSecret_OrgIsolation(t *testing.T) {
	// Verify that two different orgs with the same input name produce different
	// K8s secret names, confirming tenant isolation.
	nameA := secret.BuildManagedSecretName("org-a", "my-secret")
	nameB := secret.BuildManagedSecretName("org-b", "my-secret")
	assert.NotEqual(t, nameA, nameB, "secrets from different orgs must have different K8s names")
	assert.Contains(t, nameA, "org-a")
	assert.Contains(t, nameB, "org-b")
}
