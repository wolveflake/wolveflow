// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// grantStub implements just enough of ConfigurationServiceClient to drive
// NewWorkflowResolved. grantErr and domainErr simulate store failures
// rather than permission decisions.
type grantStub struct {
	services_pb.ConfigurationServiceClient

	processors map[string]*model_pb.Processor
	domains    map[string]*model_pb.Domain
	grants     map[string][]string // processorId -> allowed caller teams
	members    map[string][]string // teamId -> user ids
	grantErr   error
	domainErr  error
	memberErr  error

	grantReads  int
	domainReads int
	// denialWrites counts calls to RecordProcessorDenial, so tests can assert
	// that deploy-time admission does not inflate runtime denial counters.
	denialWrites int
}

func (s *grantStub) RecordProcessorDenial(_ context.Context, in *services_pb.RecordProcessorDenialRequest, _ ...grpc.CallOption) (*services_pb.RecordProcessorDenialResponse, error) {
	s.denialWrites++
	return &services_pb.RecordProcessorDenialResponse{}, nil
}

func (s *grantStub) GetProcessor(_ context.Context, in *services_pb.GetProcessorRequest, _ ...grpc.CallOption) (*services_pb.GetProcessorResponse, error) {
	proc, ok := s.processors[in.GetProcessorId()]
	if !ok {
		return &services_pb.GetProcessorResponse{}, nil
	}
	return &services_pb.GetProcessorResponse{Processor: proc}, nil
}

func (s *grantStub) GetDomain(_ context.Context, in *services_pb.GetDomainRequest, _ ...grpc.CallOption) (*services_pb.GetDomainResponse, error) {
	s.domainReads++
	if s.domainErr != nil {
		return nil, s.domainErr
	}
	return &services_pb.GetDomainResponse{Domain: s.domains[in.GetDomainId()]}, nil
}

// ListTeamMembers backs the "who to ask" half of a denial message. It is only
// ever called on the denial path.
func (s *grantStub) ListTeamMembers(_ context.Context, in *services_pb.ListTeamMembersRequest, _ ...grpc.CallOption) (*services_pb.ListTeamMembersResponse, error) {
	if s.memberErr != nil {
		return nil, s.memberErr
	}
	members := make([]*model_pb.TeamMembership, 0)
	for _, userID := range s.members[in.GetTeamId()] {
		members = append(members, &model_pb.TeamMembership{TeamId: in.GetTeamId(), UserId: userID})
	}
	return &services_pb.ListTeamMembersResponse{Members: members}, nil
}

func (s *grantStub) ListProcessorGrants(_ context.Context, in *services_pb.ListProcessorGrantsRequest, _ ...grpc.CallOption) (*services_pb.ListProcessorGrantsResponse, error) {
	s.grantReads++
	if s.grantErr != nil {
		return nil, s.grantErr
	}
	grants := make([]*model_pb.ProcessorGrant, 0)
	for _, team := range s.grants[in.GetProcessorId()] {
		grants = append(grants, &model_pb.ProcessorGrant{
			ProcessorId: in.GetProcessorId(),
			CallerTeam:  team,
		})
	}
	return &services_pb.ListProcessorGrantsResponse{Grants: grants}, nil
}

func httpProcessor(id, domain string) *model_pb.Processor {
	return &model_pb.Processor{
		Id:     id,
		Domain: domain,
		Type: &model_pb.Processor_Http{
			Http: &model_pb.HttpProcessor{
				Lambdas: []*model_pb.Lambda{{Url: "https://example.com/refund"}},
			},
		},
	}
}

func domain(id, ownerTeam string) *model_pb.Domain {
	return &model_pb.Domain{Id: id, OwnerTeam: ownerTeam}
}

func workflowRef(team, processorID string) *model_pb.Workflow {
	return &model_pb.Workflow{
		Id:   "wf-1",
		Name: "refund-customer",
		Team: team,
		Steps: []*model_pb.Step{
			{
				Id:           1,
				Name:         "refund",
				Inputs:       []uint32{0},
				ProcessorRef: &model_pb.Step_ProcessorId{ProcessorId: processorID},
			},
		},
	}
}

// The invariant this whole change exists for: resolving must not write the
// processor definition back into the workflow proto. The proto is what gets
// persisted, so anything inlined here would put the owning team's materialized
// secrets into the calling team's stored configuration, frozen at save time.
func TestNewWorkflowResolved_DoesNotMutateProto(t *testing.T) {
	proc := httpProcessor("refund_v2", "payments")
	proc.SecretConfigurationValues = map[string]*common_pb.SecretValue{
		"stripe_key": {},
	}
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": proc},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		grants:     map[string][]string{"refund_v2": {"support"}},
	}

	wf := workflowRef("support", "refund_v2")
	built, err := NewWorkflowResolved(context.Background(), wf, stub)
	require.NoError(t, err)

	// The proto keeps its reference — no processor, and therefore no secrets.
	ref, stillRef := wf.GetSteps()[0].GetProcessorRef().(*model_pb.Step_ProcessorId)
	require.True(t, stillRef, "resolving must leave the step as a processor_id reference")
	assert.Equal(t, "refund_v2", ref.ProcessorId)
	assert.Nil(t, wf.GetSteps()[0].GetProcessor(), "no processor may be inlined into the stored proto")

	// The in-memory workflow still has everything the runtime needs.
	step, err := built.StepById(1)
	require.NoError(t, err)
	require.NotNil(t, step.Processor, "the built workflow must carry the resolved processor")
	assert.Equal(t, "refund_v2", step.ProcessorID())
}

// Because nothing is inlined, every build re-reads the processor. Editing a
// processor therefore reaches services that were saved before the edit — the
// staleness bug that inlining caused.
func TestNewWorkflowResolved_PicksUpProcessorEdits(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
	}

	wf := workflowRef("payments-platform", "refund_v2")
	built, err := NewWorkflowResolved(context.Background(), wf, stub)
	require.NoError(t, err)
	step, err := built.StepById(1)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/refund", step.Processor.Proto().GetHttp().GetLambdas()[0].GetUrl())

	updated := httpProcessor("refund_v2", "payments")
	updated.GetHttp().Lambdas[0].Url = "https://example.com/refund-v3"
	stub.processors["refund_v2"] = updated

	rebuilt, err := NewWorkflowResolved(context.Background(), wf, stub)
	require.NoError(t, err)
	step, err = rebuilt.StepById(1)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/refund-v3", step.Processor.Proto().GetHttp().GetLambdas()[0].GetUrl(),
		"a rebuilt workflow must see the processor's current definition")
}

func TestNewWorkflowResolved_OwningTeamNeedsNoGrant(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("payments-platform", "refund_v2"), stub)
	require.NoError(t, err)
	assert.Equal(t, 0, stub.grantReads, "the owning team must not need a grant read")
}

// A team owning several domains reaches every processor in all of them. This is
// the case the team/domain split exists for — it is not expressible when domain
// doubles as the ownership unit.
func TestNewWorkflowResolved_TeamOwningMultipleDomains(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{
			"refund_v2":  httpProcessor("refund_v2", "payments"),
			"invoice_v1": httpProcessor("invoice_v1", "billing"),
		},
		domains: map[string]*model_pb.Domain{
			"payments": domain("payments", "payments-platform"),
			"billing":  domain("billing", "payments-platform"),
		},
	}

	for _, procID := range []string{"refund_v2", "invoice_v1"} {
		_, err := NewWorkflowResolved(context.Background(), workflowRef("payments-platform", procID), stub)
		require.NoError(t, err, procID)
	}
	assert.Equal(t, 0, stub.grantReads)
}

// Everything unassigned resolves to "the default team owns the default domain",
// so services and processors that predate teams keep working with no grants and
// without touching the domain table at all.
func TestNewWorkflowResolved_UnassignedSkipsAllLookups(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"legacy_proc": httpProcessor("legacy_proc", "")},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("", "legacy_proc"), stub)
	require.NoError(t, err)
	assert.Equal(t, 0, stub.domainReads, "the default fast path must not read the domain table")
	assert.Equal(t, 0, stub.grantReads)
}

func TestNewWorkflowResolved_CrossTeamWithGrant(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		grants:     map[string][]string{"refund_v2": {"support"}},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.NoError(t, err)
	assert.Equal(t, 1, stub.grantReads)
}

func TestNewWorkflowResolved_CrossTeamWithoutGrantIsDenied(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		grants:     map[string][]string{"refund_v2": {"risk"}}, // granted to someone else
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

// A denial has to say who can fix it. Two team names tell an author they are
// stuck without telling them what to do about it.
func TestNewWorkflowResolved_DenialNamesWhoCanGrant(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		members:    map[string][]string{"payments-platform": {"user_alice", "user_bob"}},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	assert.Contains(t, err.Error(), "user_alice")
	assert.Contains(t, err.Error(), "user_bob")
}

// The roster read is best-effort: a failure must still produce a clean
// PermissionDenied, never an infrastructure error in its place.
func TestNewWorkflowResolved_DenialSurvivesUnreadableRoster(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		memberErr:  errors.New("store unavailable"),
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	assert.Contains(t, err.Error(), "payments-platform")
}

// A denial during execution is counted, so the console can show which teams are
// blocked on a processor.
func TestNewWorkflowResolved_DenialIsCounted(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.Equal(t, 1, stub.denialWrites)
}

// Deploy-time admission asks the same question at save time. Counting those
// answers would make a service that was fixed before it ever ran look like it
// is failing in production, so admission must stay silent.
func TestCheckWorkflowAccess_DoesNotCountDenials(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
	}

	denied, err := CheckWorkflowAccess(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.NoError(t, err)
	assert.Equal(t, []string{"refund_v2"}, denied, "admission must still report the gap")
	assert.Zero(t, stub.denialWrites, "admission must not write runtime denial counters")
}

// The console parses this message to render an actionable notice with a link
// to the processor's Access panel — see
// web/src/components/inspector/PermissionDeniedNotice.tsx.
//
// Changing the wording is allowed; changing it without updating that parser
// silently downgrades the console to a plain red error box. This test exists so
// the change is noticed here, where it is made.
func TestCheckProcessorAccess_DenialMessageShapeIsParsedByTheConsole(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		members:    map[string][]string{"payments-platform": {"user_alice", "user_bob"}},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)

	// Mirrors DENIAL_RE and CONTACTS_RE in PermissionDeniedNotice.tsx.
	denial := regexp.MustCompile(
		`team "([^"]+)" is not granted access to processor "([^"]+)" in domain "([^"]+)", owned by team "([^"]+)"`)
	contacts := regexp.MustCompile(`can grant access: ([^.]+)\.`)

	fields := denial.FindStringSubmatch(err.Error())
	require.Len(t, fields, 5, "console denial parser would not match this message")
	assert.Equal(t, "support", fields[1])
	assert.Equal(t, "refund_v2", fields[2])
	assert.Equal(t, "payments", fields[3])
	assert.Equal(t, "payments-platform", fields[4])

	names := contacts.FindStringSubmatch(err.Error())
	require.Len(t, names, 2, "console contact parser would not match this message")
	assert.Equal(t, "user_alice, user_bob", names[1])
}

// Revoking a grant denies on the very next build. The workflow is rebuilt per
// step during execution, so this is what an in-flight workflow sees.
func TestNewWorkflowResolved_RevocationDeniesOnNextResolve(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		grants:     map[string][]string{"refund_v2": {"support"}},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.NoError(t, err)

	stub.grants["refund_v2"] = nil // revoke

	_, err = NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
	assert.Equal(t, 2, stub.grantReads, "grants must be re-read every build, never cached")
}

// Moving a domain to another team revokes the previous owner's implicit access
// on the next build, with no grant involved.
func TestNewWorkflowResolved_DomainOwnershipMoveRevokesImplicitAccess(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("payments-platform", "refund_v2"), stub)
	require.NoError(t, err)

	stub.domains["payments"] = domain("payments", "treasury") // ownership moves

	_, err = NewWorkflowResolved(context.Background(), workflowRef("payments-platform", "refund_v2"), stub)
	require.Error(t, err)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

// A failed grant read is infrastructure failure, not a permission decision. It
// still fails the step, but must not masquerade as PermissionDenied — callers
// distinguish the two to decide what is worth retrying.
func TestNewWorkflowResolved_GrantReadFailureIsNotPermissionDenied(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domains:    map[string]*model_pb.Domain{"payments": domain("payments", "payments-platform")},
		grantErr:   errors.New("store timeout"),
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.NotEqual(t, codes.PermissionDenied, status.Code(err))
}

// Likewise for a failed domain read — it must not be reported as a denial.
func TestNewWorkflowResolved_DomainReadFailureIsNotPermissionDenied(t *testing.T) {
	stub := &grantStub{
		processors: map[string]*model_pb.Processor{"refund_v2": httpProcessor("refund_v2", "payments")},
		domainErr:  errors.New("store timeout"),
	}

	_, err := NewWorkflowResolved(context.Background(), workflowRef("support", "refund_v2"), stub)
	require.Error(t, err)
	assert.NotEqual(t, codes.PermissionDenied, status.Code(err))
}

// Without a configuration store there is nothing to resolve against, so a
// referencing step must report that clearly rather than silently producing a
// step with no processor.
func TestNewWorkflow_ReferenceWithoutResolverIsAnError(t *testing.T) {
	_, err := NewWorkflow(workflowRef("support", "refund_v2"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no configuration store available")
}

func TestNormalizeDomainAndTeam(t *testing.T) {
	assert.Equal(t, DefaultDomain, NormalizeDomain(""))
	assert.Equal(t, DefaultDomain, NormalizeDomain("   "))
	assert.Equal(t, "payments", NormalizeDomain("Payments"))
	assert.Equal(t, "payments", NormalizeDomain("  PAYMENTS  "))

	assert.Equal(t, DefaultTeam, NormalizeTeam(""))
	assert.Equal(t, "payments-platform", NormalizeTeam("  Payments-Platform "))
}
