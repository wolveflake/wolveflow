// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	RoleMember = "member"
	RoleAdmin  = "admin"
	RoleOwner  = "owner"
)

// NormalizeOrgRole converts identity-provider and header role formats to the canonical role names used by Wolveflow.
func NormalizeOrgRole(role string) string {
	role = strings.TrimSpace(strings.ToLower(role))
	role = strings.TrimPrefix(role, "org:")

	switch role {
	case RoleOwner, RoleAdmin, RoleMember:
		return role
	default:
		return ""
	}
}

func roleRank(role string) int {
	switch NormalizeOrgRole(role) {
	case RoleMember:
		return 1
	case RoleAdmin:
		return 2
	case RoleOwner:
		return 3
	default:
		return 0
	}
}

// GetOrgRoleFromContext returns the caller's organization role from the verified identity or forwarded metadata.
func GetOrgRoleFromContext(ctx context.Context) string {
	if id, ok := IdentityFromContext(ctx); ok {
		return NormalizeOrgRole(id.OrgRole)
	}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		return NormalizeOrgRole(firstMetadataValue(md, HeaderOrgRole))
	}
	return ""
}

// RequireMinOrgRole requires the caller to have at least the provided role in the current org.
func RequireMinOrgRole(ctx context.Context, minRole string) error {
	minRole = NormalizeOrgRole(minRole)
	if minRole == "" {
		return status.Error(codes.Internal, "invalid minimum org role")
	}

	currentRole := GetOrgRoleFromContext(ctx)
	if roleRank(currentRole) < roleRank(minRole) {
		return status.Errorf(codes.PermissionDenied, "requires %s role", minRole)
	}
	return nil
}

// ResolveOrgID resolves the effective org ID for a request while rejecting spoofed overrides.
// Callers must already be scoped to a tenant via a verified identity or trusted forwarded metadata.
func ResolveOrgID(ctx context.Context, requestedOrgID string) (string, error) {
	requestedOrgID = strings.TrimSpace(requestedOrgID)

	tenant, err := MustGetTenant(ctx)
	if err != nil {
		return "", status.Error(codes.PermissionDenied, "tenant context is required")
	}
	if requestedOrgID != "" && requestedOrgID != tenant.OrgId {
		return "", status.Error(codes.PermissionDenied, "org_id does not match authenticated organization")
	}
	return tenant.OrgId, nil
}

// ActorSummary returns actor fields suitable for structured logging.
func ActorSummary(ctx context.Context) []any {
	if id, ok := IdentityFromContext(ctx); ok {
		return []any{
			"org_id", id.OrgID,
			"user_id", id.UserID,
			"org_role", NormalizeOrgRole(id.OrgRole),
		}
	}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		return []any{
			"org_id", firstMetadataValue(md, HeaderOrgID),
			"user_id", firstMetadataValue(md, HeaderUserID),
			"org_role", NormalizeOrgRole(firstMetadataValue(md, HeaderOrgRole)),
		}
	}
	return []any{"org_id", "", "user_id", "", "org_role", ""}
}

// RequireAnyOrgRole requires the caller to hold one of the accepted roles.
func RequireAnyOrgRole(ctx context.Context, roles ...string) error {
	currentRole := GetOrgRoleFromContext(ctx)
	for _, role := range roles {
		if currentRole == NormalizeOrgRole(role) {
			return nil
		}
	}
	return status.Errorf(codes.PermissionDenied, "requires one of roles: %s", strings.Join(roles, ", "))
}

func roleString(ctx context.Context) string {
	role := GetOrgRoleFromContext(ctx)
	if role == "" {
		return "unknown"
	}
	return role
}

// ExplainRoleRequirement returns a consistent human-readable description for logs and tests.
func ExplainRoleRequirement(minRole string) string {
	minRole = NormalizeOrgRole(minRole)
	if minRole == "" {
		return "unknown"
	}
	return fmt.Sprintf("%s-or-higher", minRole)
}
