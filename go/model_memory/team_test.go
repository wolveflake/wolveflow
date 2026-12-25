// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

const (
	testOrg     = "org_1"
	adminUser   = "user_admin"
	memberUser  = "user_member"
	outsideUser = "user_outside"
)

// adminCtx is an org admin, which is what creating a team requires.
func adminCtx(userID string) context.Context {
	return auth.TestContextWithRole(testOrg, userID, auth.RoleAdmin)
}

// memberCtx is an org member: no org-admin bypass, so team membership is what
// authorizes anything team-scoped.
func memberCtx(userID string) context.Context {
	return auth.TestContextWithRole(testOrg, userID, auth.RoleMember)
}

func newStoreWithTeam(t *testing.T, teamID string) *ConfigurationStore {
	t.Helper()
	store := NewConfigurationStore()
	_, err := store.CreateTeam(adminCtx(adminUser), &services_pb.CreateTeamRequest{
		Team: &model_pb.Team{Id: teamID, Name: teamID},
	})
	require.NoError(t, err)
	return store
}

func TestCreateTeam_SeedsCreatorAsAdmin(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	resp, err := store.ListMyTeams(adminCtx(adminUser), &services_pb.ListMyTeamsRequest{})
	require.NoError(t, err)
	require.Len(t, resp.GetMemberships(), 1)
	assert.Equal(t, "payments", resp.GetMemberships()[0].GetTeamId())
	assert.Equal(t, model_pb.TeamRole_TEAM_ROLE_ADMIN, resp.GetMemberships()[0].GetRole())
}

func TestCreateTeam_RejectsDuplicate(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	_, err := store.CreateTeam(adminCtx(adminUser), &services_pb.CreateTeamRequest{
		Team: &model_pb.Team{Id: "payments"},
	})
	assert.Equal(t, codes.AlreadyExists, status.Code(err))
}

func TestListMyTeams_IsScopedToTheCaller(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	// A different user in the same org sees nothing. The identity comes from
	// the context, so there is no parameter to enumerate someone else with.
	resp, err := store.ListMyTeams(memberCtx(outsideUser), &services_pb.ListMyTeamsRequest{})
	require.NoError(t, err)
	assert.Empty(t, resp.GetMemberships())
}

func TestPutTeamMembership_RequiresTeamAdmin(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	// A plain org member who is not on the team cannot add anyone to it.
	_, err := store.PutTeamMembership(memberCtx(outsideUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "payments", UserId: outsideUser, Role: model_pb.TeamRole_TEAM_ROLE_ADMIN},
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestPutTeamMembership_MemberCannotPromoteThemselves(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	_, err := store.PutTeamMembership(adminCtx(adminUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "payments", UserId: memberUser, Role: model_pb.TeamRole_TEAM_ROLE_MEMBER},
	})
	require.NoError(t, err)

	// MEMBER is not ADMIN, so the added user cannot change the team's roster —
	// including granting themselves ADMIN.
	_, err = store.PutTeamMembership(memberCtx(memberUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "payments", UserId: memberUser, Role: model_pb.TeamRole_TEAM_ROLE_ADMIN},
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestPutTeamMembership_TeamAdminCannotReachAnotherTeam(t *testing.T) {
	store := newStoreWithTeam(t, "payments")
	_, err := store.CreateTeam(adminCtx("user_identity_admin"), &services_pb.CreateTeamRequest{
		Team: &model_pb.Team{Id: "identity"},
	})
	require.NoError(t, err)

	// adminUser administers "payments". That must not let them add themselves
	// to "identity" and inherit every processor its domains contain.
	_, err = store.PutTeamMembership(memberCtx(adminUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "identity", UserId: adminUser, Role: model_pb.TeamRole_TEAM_ROLE_ADMIN},
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestDeleteTeamMembership_RemovesTheUser(t *testing.T) {
	store := newStoreWithTeam(t, "payments")
	_, err := store.PutTeamMembership(adminCtx(adminUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "payments", UserId: memberUser},
	})
	require.NoError(t, err)

	_, err = store.DeleteTeamMembership(adminCtx(adminUser), &services_pb.DeleteTeamMembershipRequest{
		TeamId: "payments", UserId: memberUser,
	})
	require.NoError(t, err)

	resp, err := store.ListMyTeams(memberCtx(memberUser), &services_pb.ListMyTeamsRequest{})
	require.NoError(t, err)
	assert.Empty(t, resp.GetMemberships())
}

func TestDeleteTeam_BlockedWhileItOwnsDomains(t *testing.T) {
	store := newStoreWithTeam(t, "payments")
	_, err := store.PutDomain(adminCtx(adminUser), &services_pb.PutDomainRequest{
		Domain: &model_pb.Domain{Id: "billing", OwnerTeam: "payments"},
	})
	require.NoError(t, err)

	// Deleting the team would leave "billing" naming an owner that no longer
	// exists, and DomainOwner would fall back to the default team — silently
	// opening every processor in it.
	_, err = store.DeleteTeam(adminCtx(adminUser), &services_pb.DeleteTeamRequest{TeamId: "payments"})
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestDeleteTeam_ClearsMemberships(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	_, err := store.DeleteTeam(adminCtx(adminUser), &services_pb.DeleteTeamRequest{TeamId: "payments"})
	require.NoError(t, err)

	resp, err := store.ListMyTeams(adminCtx(adminUser), &services_pb.ListMyTeamsRequest{})
	require.NoError(t, err)
	assert.Empty(t, resp.GetMemberships(), "memberships must not outlive the team that authorizes them")
}

// --- grant authority --------------------------------------------------------

// grantFixture builds an org where team "payments" owns domain "payments",
// which contains processor "refund_v2", and team "identity" exists separately.
func grantFixture(t *testing.T) *ConfigurationStore {
	t.Helper()
	store := newStoreWithTeam(t, "payments")
	_, err := store.CreateTeam(adminCtx("user_identity_admin"), &services_pb.CreateTeamRequest{
		Team: &model_pb.Team{Id: "identity"},
	})
	require.NoError(t, err)

	_, err = store.PutDomain(adminCtx(adminUser), &services_pb.PutDomainRequest{
		Domain: &model_pb.Domain{Id: "payments", OwnerTeam: "payments"},
	})
	require.NoError(t, err)

	_, err = store.CreateProcessor(adminCtx(adminUser), &services_pb.CreateProcessorRequest{
		Processor: &model_pb.Processor{
			Id:     "refund_v2",
			Domain: "payments",
			Type: &model_pb.Processor_Http{
				Http: &model_pb.HttpProcessor{
					Lambdas: []*model_pb.Lambda{{Url: "https://example.com/refund"}},
				},
			},
		},
	})
	require.NoError(t, err)
	return store
}

func TestPutProcessorGrant_PlainMemberOfOwningTeamMayGrant(t *testing.T) {
	store := grantFixture(t)

	// A MEMBER, not an admin, and only an org member — granting is giving away
	// your own team's resource, so no elevated role is needed.
	_, err := store.PutTeamMembership(adminCtx(adminUser), &services_pb.PutTeamMembershipRequest{
		Membership: &model_pb.TeamMembership{TeamId: "payments", UserId: memberUser, Role: model_pb.TeamRole_TEAM_ROLE_MEMBER},
	})
	require.NoError(t, err)

	_, err = store.PutProcessorGrant(memberCtx(memberUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	resp, err := store.ListProcessorGrants(memberCtx(memberUser), &services_pb.ListProcessorGrantsRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetGrants(), 1)
	assert.Equal(t, "identity", resp.GetGrants()[0].GetCallerTeam())
	assert.Equal(t, memberUser, resp.GetGrants()[0].GetGrantedBy())
}

func TestPutProcessorGrant_ReceivingTeamCannotGrantItself(t *testing.T) {
	store := grantFixture(t)

	// The whole point of checking the OWNING team: identity must not be able to
	// hand itself access to a processor payments owns.
	_, err := store.PutProcessorGrant(memberCtx("user_identity_admin"), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestPutProcessorGrant_OutsiderCannotGrant(t *testing.T) {
	store := grantFixture(t)

	_, err := store.PutProcessorGrant(memberCtx(outsideUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestPutProcessorGrant_OwningTeamNeedsNoGrant(t *testing.T) {
	store := grantFixture(t)

	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "payments"},
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestDeleteProcessorGrant_RequiresOwningTeam(t *testing.T) {
	store := grantFixture(t)
	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	// identity holds the grant but must not be able to revoke — or re-grant —
	// on payments' behalf.
	_, err = store.DeleteProcessorGrant(memberCtx("user_identity_admin"), &services_pb.DeleteProcessorGrantRequest{
		ProcessorId: "refund_v2", CallerTeam: "identity",
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	_, err = store.DeleteProcessorGrant(adminCtx(adminUser), &services_pb.DeleteProcessorGrantRequest{
		ProcessorId: "refund_v2", CallerTeam: "identity",
	})
	require.NoError(t, err)

	resp, err := store.ListProcessorGrants(adminCtx(adminUser), &services_pb.ListProcessorGrantsRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	assert.Empty(t, resp.GetGrants())
}

// --- deploy-time admission and the dependency index -------------------------

// refWorkflow builds a service that calls refund_v2 by reference rather than
// inlining it — only referencing steps need a grant or an index row.
func refWorkflow(id, team string) *model_pb.Workflow {
	return &model_pb.Workflow{
		Id:   id,
		Name: id,
		Team: team,
		Steps: []*model_pb.Step{{
			Id:           1,
			Name:         "refund",
			Inputs:       []uint32{0},
			ProcessorRef: &model_pb.Step_ProcessorId{ProcessorId: "refund_v2"},
		}},
	}
}

func TestAdmitWorkflow_RejectsSaveWithoutAGrant(t *testing.T) {
	store := grantFixture(t)

	// identity does not own the payments domain and holds no grant, so this
	// service would die on step 1. It must not be savable.
	_, err := store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_identity", "identity"),
	})
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	assert.Contains(t, err.Error(), "refund_v2", "the error must name what is missing")
}

func TestAdmitWorkflow_AcceptsOnceGranted(t *testing.T) {
	store := grantFixture(t)
	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	_, err = store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_identity", "identity"),
	})
	require.NoError(t, err)
}

func TestAdmitWorkflow_OwningTeamNeedsNoGrant(t *testing.T) {
	store := grantFixture(t)

	_, err := store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_payments", "payments"),
	})
	require.NoError(t, err)
}

func TestListWorkflowsByProcessor_ReportsCallersAndAccess(t *testing.T) {
	store := grantFixture(t)
	_, err := store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_payments", "payments"),
	})
	require.NoError(t, err)

	resp, err := store.ListWorkflowsByProcessor(adminCtx(adminUser), &services_pb.ListWorkflowsByProcessorRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetWorkflows(), 1)
	assert.Equal(t, "svc_payments", resp.GetWorkflows()[0].GetWorkflowCfgId())
	assert.Equal(t, "payments", resp.GetWorkflows()[0].GetTeam())
	assert.True(t, resp.GetWorkflows()[0].GetHasAccess())
}

// The point of has_access: after a revoke the caller is still listed, now
// flagged as broken. That distinction is what makes the list usable before a
// change rather than only after one.
func TestListWorkflowsByProcessor_FlagsCallersThatLostAccess(t *testing.T) {
	store := grantFixture(t)
	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)
	_, err = store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_identity", "identity"),
	})
	require.NoError(t, err)

	_, err = store.DeleteProcessorGrant(adminCtx(adminUser), &services_pb.DeleteProcessorGrantRequest{
		ProcessorId: "refund_v2", CallerTeam: "identity",
	})
	require.NoError(t, err)

	resp, err := store.ListWorkflowsByProcessor(adminCtx(adminUser), &services_pb.ListWorkflowsByProcessorRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetWorkflows(), 1)
	assert.False(t, resp.GetWorkflows()[0].GetHasAccess(), "a revoked caller stays listed, flagged broken")
}

func TestListWorkflowsByProcessor_ForgetsDeletedServices(t *testing.T) {
	store := grantFixture(t)
	_, err := store.SetWorkflowConfiguration(adminCtx(adminUser), &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: refWorkflow("svc_payments", "payments"),
	})
	require.NoError(t, err)

	_, err = store.DeleteWorkflowConfiguration(adminCtx(adminUser), &services_pb.DeleteWorkflowConfigurationRequest{
		WorkflowCfgId: "svc_payments",
	})
	require.NoError(t, err)

	resp, err := store.ListWorkflowsByProcessor(adminCtx(adminUser), &services_pb.ListWorkflowsByProcessorRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	assert.Empty(t, resp.GetWorkflows())
}

// --- team capabilities ------------------------------------------------------

func TestListTeamCapabilities_SeparatesOwnedFromGranted(t *testing.T) {
	store := grantFixture(t)
	ctx := adminCtx(adminUser)

	// A second processor in a domain identity owns.
	_, err := store.PutDomain(ctx, &services_pb.PutDomainRequest{
		Domain: &model_pb.Domain{Id: "identity", OwnerTeam: "identity"},
	})
	require.NoError(t, err)
	_, err = store.CreateProcessor(ctx, &services_pb.CreateProcessorRequest{
		Processor: &model_pb.Processor{
			Id:     "verify_id",
			Domain: "identity",
			Type: &model_pb.Processor_Http{
				Http: &model_pb.HttpProcessor{Lambdas: []*model_pb.Lambda{{Url: "https://example.com/v"}}},
			},
		},
	})
	require.NoError(t, err)

	_, err = store.PutProcessorGrant(ctx, &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	resp, err := store.ListTeamCapabilities(ctx, &services_pb.ListTeamCapabilitiesRequest{
		TeamId: "identity",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetCapabilities(), 2)

	// Sorted by domain: "identity" before "payments".
	assert.Equal(t, "verify_id", resp.GetCapabilities()[0].GetProcessorId())
	assert.Equal(t, services_pb.CapabilityAccess_CAPABILITY_ACCESS_OWNED,
		resp.GetCapabilities()[0].GetAccess())

	assert.Equal(t, "refund_v2", resp.GetCapabilities()[1].GetProcessorId())
	assert.Equal(t, services_pb.CapabilityAccess_CAPABILITY_ACCESS_GRANTED,
		resp.GetCapabilities()[1].GetAccess())
	assert.Equal(t, adminUser, resp.GetCapabilities()[1].GetGrantedBy())
}

// A team with no domains and no grants can call nothing — and must be told so
// rather than shown every processor in the org.
func TestListTeamCapabilities_EmptyForATeamWithNothing(t *testing.T) {
	store := grantFixture(t)

	resp, err := store.ListTeamCapabilities(adminCtx(adminUser), &services_pb.ListTeamCapabilitiesRequest{
		TeamId: "identity",
	})
	require.NoError(t, err)
	assert.Empty(t, resp.GetCapabilities())
}

// Owning the domain wins over a redundant grant: reporting the grant as the
// reason would imply revoking it removes access, which it would not.
func TestListTeamCapabilities_OwnershipWinsOverRedundantGrant(t *testing.T) {
	store := grantFixture(t)
	ctx := adminCtx(adminUser)

	_, err := store.PutProcessorGrant(ctx, &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	// Hand the domain to identity. It now owns refund_v2 *and* holds a grant on
	// it — a state PutProcessorGrant refuses to create directly, but which
	// arises whenever a domain changes hands after a grant was made.
	_, err = store.PutDomain(ctx, &services_pb.PutDomainRequest{
		Domain: &model_pb.Domain{Id: "payments", OwnerTeam: "identity"},
	})
	require.NoError(t, err)

	resp, err := store.ListTeamCapabilities(ctx, &services_pb.ListTeamCapabilitiesRequest{
		TeamId: "identity",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetCapabilities(), 1)
	assert.Equal(t, "refund_v2", resp.GetCapabilities()[0].GetProcessorId())
	assert.Equal(t, services_pb.CapabilityAccess_CAPABILITY_ACCESS_OWNED,
		resp.GetCapabilities()[0].GetAccess(),
		"revoking the grant would not remove access, so ownership is the honest reason")
}

// --- denial reporting -------------------------------------------------------

func TestListProcessorDenials_AggregatesByTeamLoudestFirst(t *testing.T) {
	store := grantFixture(t)
	ctx := adminCtx(adminUser)

	for i := 0; i < 3; i++ {
		_, err := store.RecordProcessorDenial(ctx, &services_pb.RecordProcessorDenialRequest{
			ProcessorId: "refund_v2", CallerTeam: "identity",
		})
		require.NoError(t, err)
	}
	_, err := store.RecordProcessorDenial(ctx, &services_pb.RecordProcessorDenialRequest{
		ProcessorId: "refund_v2", CallerTeam: "risk",
	})
	require.NoError(t, err)

	resp, err := store.ListProcessorDenials(ctx, &services_pb.ListProcessorDenialsRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Len(t, resp.GetSummaries(), 2)

	// Loudest first: the team hitting the wall hardest is the one to act on.
	assert.Equal(t, "identity", resp.GetSummaries()[0].GetCallerTeam())
	assert.EqualValues(t, 3, resp.GetSummaries()[0].GetDenials())
	assert.Equal(t, "risk", resp.GetSummaries()[1].GetCallerTeam())
	assert.EqualValues(t, 1, resp.GetSummaries()[1].GetDenials())
	assert.EqualValues(t, 4, resp.GetTotal())
	assert.NotZero(t, resp.GetSummaries()[0].GetLastDeniedHourMs())
}

func TestListProcessorDenials_EmptyWhenNothingDenied(t *testing.T) {
	store := grantFixture(t)

	resp, err := store.ListProcessorDenials(adminCtx(adminUser), &services_pb.ListProcessorDenialsRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	assert.Empty(t, resp.GetSummaries())
	assert.Zero(t, resp.GetTotal())
}

func TestRecordProcessorDenial_RequiresBothFields(t *testing.T) {
	store := grantFixture(t)

	_, err := store.RecordProcessorDenial(adminCtx(adminUser), &services_pb.RecordProcessorDenialRequest{
		ProcessorId: "refund_v2",
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

// --- grant audit ------------------------------------------------------------

func TestGrantAudit_RevocationDoesNotEraseTheRecord(t *testing.T) {
	store := grantFixture(t)

	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	_, err = store.DeleteProcessorGrant(adminCtx(adminUser), &services_pb.DeleteProcessorGrantRequest{
		ProcessorId: "refund_v2", CallerTeam: "identity",
	})
	require.NoError(t, err)

	// processor_grant is empty, so this is the only surviving evidence that
	// identity ever had access — and of who took it away.
	grants, err := store.ListProcessorGrants(adminCtx(adminUser), &services_pb.ListProcessorGrantsRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Empty(t, grants.GetGrants())

	audit, err := store.ListGrantAudit(adminCtx(adminUser), &services_pb.ListGrantAuditRequest{
		ProcessorId: "refund_v2",
	})
	require.NoError(t, err)
	require.Len(t, audit.GetEntries(), 2)

	// Newest first.
	assert.Equal(t, "revoked", audit.GetEntries()[0].GetAction())
	assert.Equal(t, "granted", audit.GetEntries()[1].GetAction())
	for _, entry := range audit.GetEntries() {
		assert.Equal(t, "identity", entry.GetCallerTeam())
		assert.Equal(t, adminUser, entry.GetActor())
		// Ownership at the time of the action, not resolved on read.
		assert.Equal(t, "payments", entry.GetOwnerTeam())
		assert.Equal(t, "payments", entry.GetDomainId())
	}
}

func TestGrantAudit_ReadableByTeam(t *testing.T) {
	store := grantFixture(t)
	_, err := store.PutProcessorGrant(adminCtx(adminUser), &services_pb.PutProcessorGrantRequest{
		Grant: &model_pb.ProcessorGrant{ProcessorId: "refund_v2", CallerTeam: "identity"},
	})
	require.NoError(t, err)

	audit, err := store.ListGrantAudit(adminCtx(adminUser), &services_pb.ListGrantAuditRequest{
		CallerTeam: "identity",
	})
	require.NoError(t, err)
	require.Len(t, audit.GetEntries(), 1)
	assert.Equal(t, "refund_v2", audit.GetEntries()[0].GetProcessorId())
}

func TestGrantAudit_RejectsAmbiguousQuery(t *testing.T) {
	store := grantFixture(t)

	// Both set, and neither set, are equally meaningless: the two are separate
	// orderings of the same records, not filters that compose.
	_, err := store.ListGrantAudit(adminCtx(adminUser), &services_pb.ListGrantAuditRequest{
		ProcessorId: "refund_v2", CallerTeam: "identity",
	})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = store.ListGrantAudit(adminCtx(adminUser), &services_pb.ListGrantAuditRequest{})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

// --- workflow.team stamping -------------------------------------------------

func saveWorkflow(t *testing.T, store *ConfigurationStore, ctx context.Context, team string) (*model_pb.Workflow, error) {
	t.Helper()
	wf := &model_pb.Workflow{
		Id:   "svc_1",
		Name: "refund-customer",
		Team: team,
		Steps: []*model_pb.Step{{
			Id:     1,
			Name:   "refund",
			Inputs: []uint32{0},
			ProcessorRef: &model_pb.Step_Processor{
				Processor: &model_pb.Processor{
					Id: "refund_v2",
					Type: &model_pb.Processor_Http{
						Http: &model_pb.HttpProcessor{
							Lambdas: []*model_pb.Lambda{{Url: "https://example.com/refund"}},
						},
					},
				},
			},
		}},
	}
	_, err := store.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: wf})
	return wf, err
}

func TestStampWorkflowTeam_NoTeamsResolvesToDefault(t *testing.T) {
	store := NewConfigurationStore()

	wf, err := saveWorkflow(t, store, adminCtx(adminUser), "")
	require.NoError(t, err)
	assert.Equal(t, "default", wf.GetTeam(), "a solo org must never be asked to pick a team")
}

func TestStampWorkflowTeam_SingleTeamStampsSilently(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	wf, err := saveWorkflow(t, store, adminCtx(adminUser), "")
	require.NoError(t, err)
	assert.Equal(t, "payments", wf.GetTeam())
}

func TestStampWorkflowTeam_MultipleTeamsRequiresAChoice(t *testing.T) {
	store := newStoreWithTeam(t, "payments")
	_, err := store.CreateTeam(adminCtx(adminUser), &services_pb.CreateTeamRequest{Team: &model_pb.Team{Id: "identity"}})
	require.NoError(t, err)

	// Guessing would silently decide which team's processors the service can
	// reach, so the author must say.
	_, err = saveWorkflow(t, store, adminCtx(adminUser), "")
	assert.Equal(t, codes.InvalidArgument, status.Code(err))

	wf, err := saveWorkflow(t, store, adminCtx(adminUser), "identity")
	require.NoError(t, err)
	assert.Equal(t, "identity", wf.GetTeam())
}

func TestStampWorkflowTeam_IsIdempotentOnResave(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	wf, err := saveWorkflow(t, store, adminCtx(adminUser), "payments")
	require.NoError(t, err)
	require.Equal(t, "payments", wf.GetTeam())

	// Re-saving must not rewrite the owning team.
	wf, err = saveWorkflow(t, store, adminCtx(adminUser), wf.GetTeam())
	require.NoError(t, err)
	assert.Equal(t, "payments", wf.GetTeam())
}

func TestStampWorkflowTeam_SkippedWithoutAUserIdentity(t *testing.T) {
	store := newStoreWithTeam(t, "payments")

	// A service-to-service registration — the state engine persisting an inline
	// sub-workflow — carries an org but no user. The inherited team must
	// survive rather than being reset to the default.
	ctx := auth.TestContextWithRole(testOrg, "", auth.RoleAdmin)
	wf, err := saveWorkflow(t, store, ctx, "payments")
	require.NoError(t, err)
	assert.Equal(t, "payments", wf.GetTeam())
}
