// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret_manager

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/auth"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func refValue(name, key string) *common_pb.SecretValue {
	return &common_pb.SecretValue{Source: &common_pb.SecretValue_K8SSecretRef{
		K8SSecretRef: &common_pb.K8SSecretRef{Name: name, Key: key},
	}}
}

func TestLocalSecretService_UpsertResolveListDelete(t *testing.T) {
	s := NewLocalSecretService()
	ctx := auth.TestContext("org-a", "u")

	resp, err := s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "github", Key: "token", Value: "v1"})
	require.NoError(t, err)
	assert.Equal(t, "github", resp.GetRef().GetName())
	assert.Equal(t, "token", resp.GetRef().GetKey())
	assert.Empty(t, resp.GetRef().GetNamespace())

	_, err = s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "github", Key: "token", Value: "v2"})
	require.NoError(t, err)
	_, err = s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "github", Key: "app_id", Value: "42"})
	require.NoError(t, err)

	got, err := s.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: refValue(resp.GetRef().GetName(), resp.GetRef().GetKey())})
	require.NoError(t, err)
	assert.Equal(t, "v2", got.GetValue())

	list, err := s.ListSecrets(ctx, &services_pb.ListSecretsRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetSecrets(), 1)
	assert.Equal(t, "github", list.GetSecrets()[0].GetName())
	assert.Equal(t, []string{"app_id", "token"}, list.GetSecrets()[0].GetKeys())

	_, err = s.DeleteSecretKey(ctx, &services_pb.DeleteSecretKeyRequest{Name: "github", Key: "token"})
	require.NoError(t, err)
	_, err = s.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: refValue("github", "token")})
	assert.Equal(t, codes.NotFound, status.Code(err))

	// Removing the last key removes the secret.
	_, err = s.DeleteSecretKey(ctx, &services_pb.DeleteSecretKeyRequest{Name: "github", Key: "app_id"})
	require.NoError(t, err)
	list, err = s.ListSecrets(ctx, &services_pb.ListSecretsRequest{})
	require.NoError(t, err)
	assert.Empty(t, list.GetSecrets())
}

func TestLocalSecretService_DeleteSecret(t *testing.T) {
	s := NewLocalSecretService()
	ctx := auth.TestContext("org-a", "u")
	_, err := s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "n", Key: "k", Value: "v"})
	require.NoError(t, err)

	_, err = s.DeleteSecret(ctx, &services_pb.DeleteSecretRequest{Name: "n"})
	require.NoError(t, err)
	_, err = s.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: refValue("n", "k")})
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestLocalSecretService_IsolatesOrgs(t *testing.T) {
	s := NewLocalSecretService()
	_, err := s.UpsertSecret(auth.TestContext("org-a", "u"), &services_pb.UpsertSecretRequest{Name: "n", Key: "k", Value: "a-only"})
	require.NoError(t, err)

	ctxB := auth.TestContext("org-b", "u")
	_, err = s.ResolveSecret(ctxB, &services_pb.ResolveSecretRequest{Secret: refValue("n", "k")})
	assert.Equal(t, codes.NotFound, status.Code(err))
	list, err := s.ListSecrets(ctxB, &services_pb.ListSecretsRequest{})
	require.NoError(t, err)
	assert.Empty(t, list.GetSecrets())
}

func TestLocalSecretService_ResolveText(t *testing.T) {
	s := NewLocalSecretService()
	got, err := s.ResolveSecret(auth.TestContext("org-a", "u"), &services_pb.ResolveSecretRequest{
		Secret: &common_pb.SecretValue{Source: &common_pb.SecretValue_Text{Text: "inline"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "inline", got.GetValue())
}

func TestLocalSecretService_Validation(t *testing.T) {
	s := NewLocalSecretService()
	ctx := auth.TestContext("org-a", "u")

	_, err := s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Key: "k", Value: "v"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "n", Value: "v"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = s.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = s.DeleteSecretKey(ctx, &services_pb.DeleteSecretKeyRequest{Name: "missing", Key: "k"})
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestLocalSecretService_RequiresAdminToWrite(t *testing.T) {
	s := NewLocalSecretService()
	ctx := auth.TestContextWithRole("org-a", "u", auth.RoleMember)

	_, err := s.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{Name: "n", Key: "k", Value: "v"})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = s.ListSecrets(ctx, &services_pb.ListSecretsRequest{})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}
