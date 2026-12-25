// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"

	"google.golang.org/grpc/metadata"
)

// TestContext returns a context with tenant metadata suitable for testing.
// It sets both wolveflow-x-org-id and wolveflow-x-user-id in gRPC incoming
// metadata so that MustGetTenant can extract them.
func TestContext(orgID, userID string) context.Context {
	return TestContextWithRole(orgID, userID, RoleAdmin)
}

// TestContextWithRole returns a context with tenant metadata and org role suitable for testing.
func TestContextWithRole(orgID, userID, role string) context.Context {
	md := metadata.Pairs(
		HeaderOrgID, orgID,
		HeaderUserID, userID,
		HeaderOrgRole, NormalizeOrgRole(role),
	)
	return metadata.NewIncomingContext(context.Background(), md)
}
