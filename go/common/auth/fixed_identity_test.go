// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

var localOwner = Identity{OrgID: "local", UserID: "local-user", OrgRole: RoleOwner}

func TestFixedIdentityUnaryInterceptorOverridesCaller(t *testing.T) {
	// The caller claims another org through forwarded metadata; the fixed
	// identity must win.
	ctx := TestContextWithRole("other-org", "other-user", RoleMember)

	var tenantOrg string
	var roleErr error
	_, err := FixedIdentityUnaryInterceptor(localOwner)(ctx, nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, _ interface{}) (interface{}, error) {
		tenant, err := MustGetTenant(ctx)
		require.NoError(t, err)
		tenantOrg = tenant.OrgId
		roleErr = RequireMinOrgRole(ctx, RoleOwner)
		return nil, nil
	})
	require.NoError(t, err)
	assert.Equal(t, "local", tenantOrg)
	assert.NoError(t, roleErr)
}

type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (f *fakeServerStream) Context() context.Context { return f.ctx }

func TestFixedIdentityStreamInterceptor(t *testing.T) {
	stream := &fakeServerStream{ctx: context.Background()}

	var got *Identity
	err := FixedIdentityStreamInterceptor(localOwner)(nil, stream, &grpc.StreamServerInfo{}, func(_ interface{}, ss grpc.ServerStream) error {
		got, _ = IdentityFromContext(ss.Context())
		return nil
	})
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, localOwner, *got)
}
