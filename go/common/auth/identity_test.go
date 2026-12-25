// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestIdentityFromContext(t *testing.T) {
	tests := []struct {
		name   string
		ctx    context.Context
		wantOK bool
	}{
		{name: "empty context", ctx: context.Background(), wantOK: false},
		{name: "nil identity", ctx: ContextWithIdentity(context.Background(), nil), wantOK: false},
		{name: "identity set", ctx: ContextWithIdentity(context.Background(), &Identity{OrgID: "org_1"}), wantOK: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := IdentityFromContext(tt.ctx)
			assert.Equal(t, tt.wantOK, ok)
		})
	}
}

func TestMustGetTenantPrefersIdentityOverMetadata(t *testing.T) {
	ctx := TestContext("org_header", "user_header")
	ctx = ContextWithIdentity(ctx, &Identity{OrgID: "org_verified", UserID: "user_verified", OrgRole: "org:member"})

	tenant, err := MustGetTenant(ctx)
	require.NoError(t, err)
	assert.Equal(t, "org_verified", tenant.OrgId)
	assert.Equal(t, "user_verified", tenant.UserId)
}

func TestMustGetTenantRejectsIdentityWithoutOrg(t *testing.T) {
	// A verified caller without an active organization must not fall back to
	// forwarded metadata.
	ctx := TestContext("org_header", "user_header")
	ctx = ContextWithIdentity(ctx, &Identity{UserID: "user_verified"})

	_, err := MustGetTenant(ctx)
	assert.ErrorContains(t, err, "organization membership required")
}

func TestRoleChecksUseIdentity(t *testing.T) {
	tests := []struct {
		name    string
		role    string
		minRole string
		wantErr bool
	}{
		{name: "admin meets admin", role: "org:admin", minRole: RoleAdmin},
		{name: "owner meets admin", role: "owner", minRole: RoleAdmin},
		{name: "member below admin", role: "org:member", minRole: RoleAdmin, wantErr: true},
		{name: "unknown role is read-only", role: "org:billing", minRole: RoleMember, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := ContextWithIdentity(context.Background(), &Identity{OrgID: "org_1", UserID: "user_1", OrgRole: tt.role})
			err := RequireMinOrgRole(ctx, tt.minRole)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestActorSummaryUsesIdentity(t *testing.T) {
	ctx := ContextWithIdentity(context.Background(), &Identity{OrgID: "org_1", UserID: "user_1", OrgRole: "org:admin"})
	assert.Equal(t, []any{"org_id", "org_1", "user_id", "user_1", "org_role", RoleAdmin}, ActorSummary(ctx))
}

func TestForwardTenantInterceptorForwardsIdentity(t *testing.T) {
	ctx := ContextWithIdentity(context.Background(), &Identity{OrgID: "org_1", UserID: "user_1", OrgRole: "org:owner"})

	var got metadata.MD
	invoker := func(ctx context.Context, _ string, _, _ interface{}, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		got, _ = metadata.FromOutgoingContext(ctx)
		return nil
	}
	require.NoError(t, ForwardTenantInterceptor()(ctx, "/svc/Method", nil, nil, nil, invoker))
	assert.Equal(t, []string{"org_1"}, got.Get(HeaderOrgID))
	assert.Equal(t, []string{"user_1"}, got.Get(HeaderUserID))
	assert.Equal(t, []string{RoleOwner}, got.Get(HeaderOrgRole))
}
