// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// TeamRoleLookup resolves a user's role within one team.
//
// It is a parameter rather than a dependency so this package stays free of the
// storage layer: both the persistent and in-memory configuration stores supply
// their own lookup, and the authorization rule itself lives in exactly one
// place.
//
// A user who is not on the team must resolve to TEAM_ROLE_UNSPECIFIED with a
// nil error. A non-nil error means the membership could not be read, which is
// an infrastructure failure and not a denial.
type TeamRoleLookup func(ctx context.Context, orgID, userID, teamID string) (model_pb.TeamRole, error)

// RequireTeamRole authorizes a team-scoped write.
//
// Org admins and owners pass unconditionally. That bypass is what makes a team
// recoverable: team membership is what authorizes membership changes, so a team
// whose last admin leaves would otherwise be permanently unmanageable.
//
// Otherwise the caller must hold at least minRole *in the team being modified*.
// Checking the target team rather than "any team the caller administers" is the
// whole point — without it, an admin of one team could add themselves to
// another and inherit every processor that team's domains contain.
func RequireTeamRole(ctx context.Context, teamID string, minRole model_pb.TeamRole, lookup TeamRoleLookup) error {
	if teamID == "" {
		return status.Error(codes.InvalidArgument, "team id is required")
	}
	if lookup == nil {
		return status.Error(codes.Internal, "team role lookup is not configured")
	}

	// Org admin bypass, evaluated first so it costs no read.
	if err := RequireMinOrgRole(ctx, RoleAdmin); err == nil {
		return nil
	}

	tenant, err := MustGetTenant(ctx)
	if err != nil {
		return err
	}
	if tenant.GetUserId() == "" {
		// Service-to-service calls carry an org but no user. They cannot be
		// evaluated against team membership, so they are denied here rather
		// than silently treated as a member.
		return status.Error(codes.PermissionDenied, "team-scoped changes require a user identity")
	}

	role, err := lookup(ctx, tenant.GetOrgId(), tenant.GetUserId(), teamID)
	if err != nil {
		return err
	}
	if role < minRole {
		return status.Errorf(codes.PermissionDenied,
			"requires %s in team %q", minRole.String(), teamID)
	}
	return nil
}
