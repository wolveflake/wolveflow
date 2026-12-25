// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// DefaultDomain is the domain of processors that predate domain ownership, and
// of any record leaving the field empty.
const DefaultDomain = "default"

// DefaultTeam is the team of services that predate team ownership, and the
// owning team of DefaultDomain. Everything unassigned therefore resolves to
// "the default team owns the default domain", so existing deployments keep
// working with no grants until teams are carved out.
const DefaultTeam = "default"

// NormalizeDomain canonicalizes a domain identifier. Empty resolves to
// DefaultDomain so that unset and "default" are the same domain, not two.
func NormalizeDomain(domain string) string {
	domain = strings.TrimSpace(strings.ToLower(domain))
	if domain == "" {
		return DefaultDomain
	}
	return domain
}

// NormalizeTeam canonicalizes a team identifier. Empty resolves to DefaultTeam.
func NormalizeTeam(team string) string {
	team = strings.TrimSpace(strings.ToLower(team))
	if team == "" {
		return DefaultTeam
	}
	return team
}

// ProcessorDomain returns the domain a processor belongs to.
func ProcessorDomain(p *model_pb.Processor) string {
	return NormalizeDomain(p.GetDomain())
}

// DomainOwner returns the team that owns a domain. A nil domain record resolves
// to DefaultTeam, which keeps unregistered domains callable by default-team
// services rather than failing closed on missing reference data.
func DomainOwner(d *model_pb.Domain) string {
	return NormalizeTeam(d.GetOwnerTeam())
}

// TeamRoleName renders a team role for the team_role text column.
//
// The name is stored rather than the enum number so a row is readable in cqlsh
// and matches the vocabulary already used for org roles in
// go/common/auth/roles.go. UNSPECIFIED stores as empty, which ParseTeamRole
// reads back as "not a member".
func TeamRoleName(role model_pb.TeamRole) string {
	switch role {
	case model_pb.TeamRole_TEAM_ROLE_ADMIN:
		return "admin"
	case model_pb.TeamRole_TEAM_ROLE_MEMBER:
		return "member"
	default:
		return ""
	}
}

// ParseTeamRole reads a team_role column back into the enum. Anything
// unrecognized resolves to UNSPECIFIED, which every authorization check treats
// as "not a member" — an unreadable role must never widen access.
func ParseTeamRole(role string) model_pb.TeamRole {
	switch strings.TrimSpace(strings.ToLower(role)) {
	case "admin":
		return model_pb.TeamRole_TEAM_ROLE_ADMIN
	case "member":
		return model_pb.TeamRole_TEAM_ROLE_MEMBER
	default:
		return model_pb.TeamRole_TEAM_ROLE_UNSPECIFIED
	}
}

// ResolveWorkflowTeam decides which team to stamp on a service being saved.
//
// The stamp happens at authoring time because execution has no user in it: by
// the time a step runs, the author is long gone, and model.Workflow.team is the
// only caller identity the permission check has.
//
// declared is whatever the client sent (the console's team picker, or the value
// already on a service being re-saved). memberships are the author's own teams.
//
//	declared set      → the author must be a member of it, unless they are an
//	                    org admin, who may assign any team
//	unset, 0 teams    → DefaultTeam; the solo case, which never sees a picker
//	unset, 1 team     → that team, stamped silently
//	unset, 2+ teams   → an error, because guessing would silently pick which
//	                    team's processors the service can reach
//
// Callers must skip this entirely when no user identity is present. A
// service-to-service registration has no memberships to read, and defaulting it
// would rewrite an inherited team to "default" and cut the service off from
// the processors it was authored against.
func ResolveWorkflowTeam(declared string, memberships []*model_pb.TeamMembership, isOrgAdmin bool) (string, error) {
	declared = strings.TrimSpace(strings.ToLower(declared))

	if declared != "" {
		if isOrgAdmin {
			return declared, nil
		}
		for _, membership := range memberships {
			if NormalizeTeam(membership.GetTeamId()) == declared {
				return declared, nil
			}
		}
		return "", status.Errorf(codes.PermissionDenied,
			"cannot save a service owned by team %q: you are not a member of it", declared)
	}

	switch len(memberships) {
	case 0:
		return DefaultTeam, nil
	case 1:
		return NormalizeTeam(memberships[0].GetTeamId()), nil
	default:
		names := make([]string, 0, len(memberships))
		for _, membership := range memberships {
			names = append(names, NormalizeTeam(membership.GetTeamId()))
		}
		return "", status.Errorf(codes.InvalidArgument,
			"team is required: you belong to %d teams (%s), so the owning team cannot be inferred",
			len(memberships), strings.Join(names, ", "))
	}
}

// WorkflowTeam returns the team that owns a service. This is the caller
// identity for permission checks — at execution time there is no user session,
// so the check reads this field rather than resolving a membership from the
// identity provider.
func WorkflowTeam(wf *model_pb.Workflow) string {
	return NormalizeTeam(wf.GetTeam())
}
