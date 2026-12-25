// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/grpcadapt"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	"github.com/wolveflake/wolveflow/go/common/secret"
	"github.com/wolveflake/wolveflow/go/configs"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// ConfigurationStore implements services_pb.ConfigurationServiceServer with in-memory storage
type ConfigurationStore struct {
	services_pb.UnimplementedConfigurationServiceServer
	mu          sync.RWMutex
	configs     map[string]*model_pb.Workflow   // key: orgId/workflowCfgId
	processors  map[string]*model_pb.Processor  // key: orgId/processorId
	triggers    map[string]*triggers_pb.Trigger // key: orgId/triggerId
	teams       map[string]*model_pb.Team
	memberships map[string]*model_pb.TeamMembership
	domains     map[string]*model_pb.Domain
	grants      map[string]*model_pb.ProcessorGrant
	// workflowRefs is the in-memory stand-in for workflow_by_processor: the
	// processor ids each service references, keyed orgId/workflowCfgId.
	workflowRefs map[string][]string
	// auditLog is append-only, matching the durable store's tables: a revocation must
	// never erase the record that access existed.
	auditLog []*model_pb.GrantAudit
	// denials mirrors the durable store's counter table: one bucket per processor,
	// calling team, and hour, rather than a row per denial.
	denials         map[string]*model_pb.ProcessorDenialBucket
	rateLimitClient services_pb.RateLimitServiceClient
	secretClient    services_pb.SecretServiceClient
}

// NewConfigurationStore creates a new in-memory configuration store
func NewConfigurationStore() *ConfigurationStore {
	return &ConfigurationStore{
		configs:      make(map[string]*model_pb.Workflow),
		processors:   make(map[string]*model_pb.Processor),
		triggers:     make(map[string]*triggers_pb.Trigger),
		teams:        make(map[string]*model_pb.Team),
		memberships:  make(map[string]*model_pb.TeamMembership),
		domains:      make(map[string]*model_pb.Domain),
		grants:       make(map[string]*model_pb.ProcessorGrant),
		workflowRefs: make(map[string][]string),
		denials:      make(map[string]*model_pb.ProcessorDenialBucket),
	}
}

// SetRateLimitClient sets the rate limit client for enforcing resource limits.
func (c *ConfigurationStore) SetRateLimitClient(rlc services_pb.RateLimitServiceClient) {
	c.rateLimitClient = rlc
}

// SetSecretClient sets the secret service client used to store plaintext secret inputs.
func (c *ConfigurationStore) SetSecretClient(secretClient services_pb.SecretServiceClient) {
	c.secretClient = secretClient
}

func tenantKey(orgID, id string) string {
	return orgID + "/" + id
}

// countOrgConfigs returns the number of workflow configs for an org. Must be called under c.mu.
func (c *ConfigurationStore) countOrgConfigs(orgID string) int {
	prefix := orgID + "/"
	count := 0
	for k := range c.configs {
		if strings.HasPrefix(k, prefix) {
			count++
		}
	}
	return count
}

func (c *ConfigurationStore) GetWorkflowConfiguration(ctx context.Context, req *services_pb.GetWorkflowConfigurationRequest) (*services_pb.GetWorkflowConfigurationResponse, error) {
	workflowCfgId := req.GetWorkflowCfgId()
	if workflowCfgId == "" {
		return nil, fmt.Errorf("workflow config id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	cfg, exists := c.configs[tenantKey(tenant.OrgId, workflowCfgId)]
	if !exists {
		return nil, fmt.Errorf("workflow configuration not found for id: %s", workflowCfgId)
	}
	return &services_pb.GetWorkflowConfigurationResponse{WorkflowCfg: cfg}, nil
}

func (c *ConfigurationStore) SetWorkflowConfiguration(ctx context.Context, req *services_pb.SetWorkflowConfigurationRequest) (*services_pb.SetWorkflowConfigurationResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowCfg := req.GetWorkflowCfg()
	if workflowCfg == nil {
		return nil, fmt.Errorf("workflow configuration cannot be nil")
	}
	if workflowCfg.Id == "" {
		return nil, fmt.Errorf("workflow configuration id cannot be empty")
	}
	if err := configs.ValidateWorkflowLambdaURLs(ctx, workflowCfg); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	workflowCfg.Tenant = tenant

	if err := c.materializeWorkflowSecrets(ctx, workflowCfg); err != nil {
		return nil, err
	}

	if err := c.stampWorkflowTeam(ctx, tenant, workflowCfg); err != nil {
		return nil, err
	}
	if err := c.admitWorkflow(ctx, workflowCfg); err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, workflowCfg.Id)

	// Quota check (only for new configs, not updates)
	if c.rateLimitClient != nil {
		if _, exists := c.configs[key]; !exists {
			count := c.countOrgConfigs(tenant.OrgId)
			rlResp, rlErr := c.rateLimitClient.CheckQuota(ctx, &services_pb.CheckQuotaRequest{
				OrgId:        tenant.OrgId,
				Resource:     "workflow_configs",
				CurrentCount: int64(count),
			})
			if rlErr != nil {
				// Fail open if rate limit service is unavailable
			} else if !rlResp.GetAllowed() {
				return nil, status.Errorf(codes.ResourceExhausted, "workflow config quota exceeded: %d/%d", rlResp.GetCurrentCount(), rlResp.GetMaxCount())
			}
		}
	}

	c.workflowRefs[key] = configs.ReferencedProcessorIds(workflowCfg)
	c.configs[key] = workflowCfg
	return &services_pb.SetWorkflowConfigurationResponse{}, nil
}

// admitWorkflow refuses to save a service that cannot call every processor it
// references. In-memory parity with the durable store.
func (c *ConfigurationStore) admitWorkflow(ctx context.Context, wf *model_pb.Workflow) error {
	denied, err := configs.CheckWorkflowAccess(ctx, wf, grpcadapt.NewConfigurationClient(c))
	if err != nil {
		return nil
	}
	if len(denied) == 0 {
		return nil
	}
	return status.Errorf(codes.PermissionDenied,
		"service %q is owned by team %q, which cannot call: %s. Ask the owning team of each to grant access, then save again.",
		wf.GetId(), configs.WorkflowTeam(wf), strings.Join(denied, ", "))
}

// ListWorkflowsByProcessor answers "which services call this processor", each
// flagged with whether it currently has access.
func (c *ConfigurationStore) ListWorkflowsByProcessor(ctx context.Context, req *services_pb.ListWorkflowsByProcessorRequest) (*services_pb.ListWorkflowsByProcessorResponse, error) {
	processorId := req.GetProcessorId()
	if processorId == "" {
		return nil, status.Error(codes.InvalidArgument, "processor id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	procResp, err := c.GetProcessor(ctx, &services_pb.GetProcessorRequest{ProcessorId: processorId})
	if err != nil {
		return nil, err
	}
	proc := procResp.GetProcessor()

	c.mu.RLock()
	type candidate struct {
		id string
		wf *model_pb.Workflow
	}
	var candidates []candidate
	prefix := tenant.OrgId + "/"
	for key, ids := range c.workflowRefs {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for _, id := range ids {
			if id != processorId {
				continue
			}
			if wf, ok := c.configs[key]; ok {
				candidates = append(candidates, candidate{id: wf.GetId(), wf: wf})
			}
			break
		}
	}
	c.mu.RUnlock()

	client := grpcadapt.NewConfigurationClient(c)
	refs := make([]*services_pb.WorkflowReference, 0, len(candidates))
	for _, item := range candidates {
		refs = append(refs, &services_pb.WorkflowReference{
			WorkflowCfgId: item.id,
			Name:          item.wf.GetName(),
			Team:          configs.WorkflowTeam(item.wf),
			HasAccess:     configs.CheckProcessorAccess(ctx, item.wf, proc, client) == nil,
		})
	}
	return &services_pb.ListWorkflowsByProcessorResponse{Workflows: refs}, nil
}

func (c *ConfigurationStore) DeleteWorkflowConfiguration(ctx context.Context, req *services_pb.DeleteWorkflowConfigurationRequest) (*services_pb.DeleteWorkflowConfigurationResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	workflowCfgId := req.GetWorkflowCfgId()
	if workflowCfgId == "" {
		return nil, fmt.Errorf("workflow config id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, workflowCfgId)
	if _, exists := c.configs[key]; !exists {
		return nil, fmt.Errorf("workflow configuration not found for id: %s", workflowCfgId)
	}

	if refs := workflowReferences(c.orgWorkflowsLocked(tenant.OrgId), c.orgTriggersLocked(tenant.OrgId), workflowCfgId); len(refs) > 0 {
		return nil, status.Error(codes.FailedPrecondition, formatRefsError("workflow", workflowCfgId, refs))
	}

	delete(c.workflowRefs, key)
	delete(c.configs, key)
	return &services_pb.DeleteWorkflowConfigurationResponse{}, nil
}

func (c *ConfigurationStore) GetConfig(ctx context.Context, req *services_pb.GetConfigRequest) (*services_pb.GetConfigResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"

	config := &configs_pb.Config{
		Workflows:  make([]*model_pb.Workflow, 0),
		Processors: make([]*model_pb.Processor, 0),
		Triggers:   make([]*triggers_pb.Trigger, 0),
	}

	for key, workflow := range c.configs {
		if strings.HasPrefix(key, prefix) {
			config.Workflows = append(config.Workflows, workflow)
		}
	}

	for key, processor := range c.processors {
		if strings.HasPrefix(key, prefix) {
			config.Processors = append(config.Processors, processor)
		}
	}

	for key, trigger := range c.triggers {
		if strings.HasPrefix(key, prefix) {
			config.Triggers = append(config.Triggers, trigger)
		}
	}

	return &services_pb.GetConfigResponse{Config: config}, nil
}

func (c *ConfigurationStore) ListProcessors(ctx context.Context, req *services_pb.ListProcessorsRequest) (*services_pb.ListProcessorsResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"
	processors := make([]*model_pb.Processor, 0)
	for key, p := range c.processors {
		if strings.HasPrefix(key, prefix) {
			processors = append(processors, p)
		}
	}
	return &services_pb.ListProcessorsResponse{Processors: processors}, nil
}

func (c *ConfigurationStore) GetProcessor(ctx context.Context, req *services_pb.GetProcessorRequest) (*services_pb.GetProcessorResponse, error) {
	processorId := req.GetProcessorId()
	if processorId == "" {
		return nil, fmt.Errorf("processor id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	processor, exists := c.processors[tenantKey(tenant.OrgId, processorId)]
	if !exists {
		return nil, fmt.Errorf("processor not found for id: %s", processorId)
	}
	return &services_pb.GetProcessorResponse{Processor: processor}, nil
}

func (c *ConfigurationStore) CreateProcessor(ctx context.Context, req *services_pb.CreateProcessorRequest) (*services_pb.CreateProcessorResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	processor := req.GetProcessor()
	if processor == nil {
		return nil, fmt.Errorf("processor cannot be nil")
	}
	if processor.Id == "" {
		return nil, fmt.Errorf("processor id cannot be empty")
	}
	if err := configs.ValidateProcessorLambdaURLs(ctx, processor); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.materializeProcessorSecrets(ctx, tenant, processor); err != nil {
		return nil, err
	}

	processor.Tenant = tenant

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, processor.Id)
	if _, exists := c.processors[key]; exists {
		return nil, fmt.Errorf("processor already exists with id: %s", processor.Id)
	}

	c.processors[key] = processor
	return &services_pb.CreateProcessorResponse{Processor: processor}, nil
}

func (c *ConfigurationStore) UpdateProcessor(ctx context.Context, req *services_pb.UpdateProcessorRequest) (*services_pb.UpdateProcessorResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	processor := req.GetProcessor()
	if processor == nil {
		return nil, fmt.Errorf("processor cannot be nil")
	}
	if processor.Id == "" {
		return nil, fmt.Errorf("processor id cannot be empty")
	}
	if err := configs.ValidateProcessorLambdaURLs(ctx, processor); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "%v", err)
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.materializeProcessorSecrets(ctx, tenant, processor); err != nil {
		return nil, err
	}

	processor.Tenant = tenant

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, processor.Id)
	if _, exists := c.processors[key]; !exists {
		return nil, fmt.Errorf("processor not found for id: %s", processor.Id)
	}

	c.processors[key] = processor
	return &services_pb.UpdateProcessorResponse{Processor: processor}, nil
}

func (c *ConfigurationStore) DeleteProcessor(ctx context.Context, req *services_pb.DeleteProcessorRequest) (*services_pb.DeleteProcessorResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	processorId := req.GetProcessorId()
	if processorId == "" {
		return nil, fmt.Errorf("processor id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, processorId)
	if _, exists := c.processors[key]; !exists {
		return nil, fmt.Errorf("processor not found for id: %s", processorId)
	}

	if refs := configs.WorkflowsReferencingProcessor(c.orgWorkflowsLocked(tenant.OrgId), processorId); len(refs) > 0 {
		return nil, status.Error(codes.FailedPrecondition, formatRefsError("processor", processorId, refs))
	}

	delete(c.processors, key)
	return &services_pb.DeleteProcessorResponse{}, nil
}

// ============================================================================
// Teams and Team Membership
//
// In-memory parity with the durable store. Memberships are keyed
// orgId/teamId/userId; the reverse index a database needs is unnecessary
// here because a map scan serves both directions.
// ============================================================================

func membershipKey(orgID, teamID, userID string) string {
	return orgID + "/" + teamID + "/" + userID
}

// teamRoleLookup satisfies auth.TeamRoleLookup. Not a member yields
// TEAM_ROLE_UNSPECIFIED with no error, which RequireTeamRole reads as denial.
func (c *ConfigurationStore) teamRoleLookup(_ context.Context, orgID, userID, teamID string) (model_pb.TeamRole, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	membership := c.memberships[membershipKey(orgID, configs.NormalizeTeam(teamID), userID)]
	return membership.GetRole(), nil
}

func (c *ConfigurationStore) CreateTeam(ctx context.Context, req *services_pb.CreateTeamRequest) (*services_pb.CreateTeamResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	team := req.GetTeam()
	if team == nil || team.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	team.Id = configs.NormalizeTeam(team.GetId())

	c.mu.Lock()
	defer c.mu.Unlock()

	key := tenantKey(tenant.OrgId, team.GetId())
	if _, exists := c.teams[key]; exists {
		return nil, status.Errorf(codes.AlreadyExists, "team %q already exists", team.GetId())
	}
	c.teams[key] = team

	// Seed the creator as the first admin, matching the durable store: a team
	// whose membership authorizes its own changes is unmanageable if empty.
	if tenant.GetUserId() != "" {
		c.memberships[membershipKey(tenant.OrgId, team.GetId(), tenant.GetUserId())] = &model_pb.TeamMembership{
			TeamId: team.GetId(),
			UserId: tenant.GetUserId(),
			Role:   model_pb.TeamRole_TEAM_ROLE_ADMIN,
		}
	}

	return &services_pb.CreateTeamResponse{Team: team}, nil
}

func (c *ConfigurationStore) GetTeam(ctx context.Context, req *services_pb.GetTeamRequest) (*services_pb.GetTeamResponse, error) {
	if req.GetTeamId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	team, ok := c.teams[tenantKey(tenant.OrgId, configs.NormalizeTeam(req.GetTeamId()))]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "team %q not found", req.GetTeamId())
	}
	return &services_pb.GetTeamResponse{Team: team}, nil
}

func (c *ConfigurationStore) ListTeams(ctx context.Context, _ *services_pb.ListTeamsRequest) (*services_pb.ListTeamsResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"
	teams := make([]*model_pb.Team, 0)
	for key, team := range c.teams {
		if strings.HasPrefix(key, prefix) {
			teams = append(teams, team)
		}
	}
	return &services_pb.ListTeamsResponse{Teams: teams}, nil
}

func (c *ConfigurationStore) DeleteTeam(ctx context.Context, req *services_pb.DeleteTeamRequest) (*services_pb.DeleteTeamResponse, error) {
	if req.GetTeamId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team id cannot be empty")
	}
	teamId := configs.NormalizeTeam(req.GetTeamId())

	if err := auth.RequireTeamRole(ctx, teamId, model_pb.TeamRole_TEAM_ROLE_ADMIN, c.teamRoleLookup); err != nil {
		return nil, err
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// A team that still owns domains cannot be removed: DomainOwner would fall
	// back to the default team and quietly widen access to every processor in
	// those domains.
	prefix := tenant.OrgId + "/"
	var owned []string
	for key, domain := range c.domains {
		if strings.HasPrefix(key, prefix) && configs.DomainOwner(domain) == teamId {
			owned = append(owned, domain.GetId())
		}
	}
	if len(owned) > 0 {
		return nil, status.Errorf(codes.FailedPrecondition,
			"team %q still owns domains (%s); reassign them first", teamId, strings.Join(owned, ", "))
	}

	memberPrefix := membershipKey(tenant.OrgId, teamId, "")
	for key := range c.memberships {
		if strings.HasPrefix(key, memberPrefix) {
			delete(c.memberships, key)
		}
	}
	delete(c.teams, tenantKey(tenant.OrgId, teamId))
	return &services_pb.DeleteTeamResponse{}, nil
}

func (c *ConfigurationStore) PutTeamMembership(ctx context.Context, req *services_pb.PutTeamMembershipRequest) (*services_pb.PutTeamMembershipResponse, error) {
	membership := req.GetMembership()
	if membership == nil {
		return nil, status.Error(codes.InvalidArgument, "membership cannot be nil")
	}
	if membership.GetTeamId() == "" {
		return nil, status.Error(codes.InvalidArgument, "membership team_id cannot be empty")
	}
	// The identity-provider subject, not an email or display name.
	if membership.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "membership user_id cannot be empty")
	}
	membership.TeamId = configs.NormalizeTeam(membership.GetTeamId())
	if membership.GetRole() == model_pb.TeamRole_TEAM_ROLE_UNSPECIFIED {
		membership.Role = model_pb.TeamRole_TEAM_ROLE_MEMBER
	}

	if err := auth.RequireTeamRole(ctx, membership.GetTeamId(), model_pb.TeamRole_TEAM_ROLE_ADMIN, c.teamRoleLookup); err != nil {
		return nil, err
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.teams[tenantKey(tenant.OrgId, membership.GetTeamId())]; !ok {
		return nil, status.Errorf(codes.NotFound, "team %q not found", membership.GetTeamId())
	}
	c.memberships[membershipKey(tenant.OrgId, membership.GetTeamId(), membership.GetUserId())] = membership
	return &services_pb.PutTeamMembershipResponse{Membership: membership}, nil
}

func (c *ConfigurationStore) DeleteTeamMembership(ctx context.Context, req *services_pb.DeleteTeamMembershipRequest) (*services_pb.DeleteTeamMembershipResponse, error) {
	if req.GetTeamId() == "" || req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team_id and user_id are required")
	}
	teamId := configs.NormalizeTeam(req.GetTeamId())

	if err := auth.RequireTeamRole(ctx, teamId, model_pb.TeamRole_TEAM_ROLE_ADMIN, c.teamRoleLookup); err != nil {
		return nil, err
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.memberships, membershipKey(tenant.OrgId, teamId, req.GetUserId()))
	return &services_pb.DeleteTeamMembershipResponse{}, nil
}

func (c *ConfigurationStore) ListTeamMembers(ctx context.Context, req *services_pb.ListTeamMembersRequest) (*services_pb.ListTeamMembersResponse, error) {
	if req.GetTeamId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := membershipKey(tenant.OrgId, configs.NormalizeTeam(req.GetTeamId()), "")
	members := make([]*model_pb.TeamMembership, 0)
	for key, membership := range c.memberships {
		if strings.HasPrefix(key, prefix) {
			members = append(members, membership)
		}
	}
	return &services_pb.ListTeamMembersResponse{Members: members}, nil
}

// SearchOrgMembers finds people in the identity provider's organization for the team picker.
//
// Calls the identity provider directly rather than reading a mirror, unlike the durable store:
// this store has no durable backing to mirror into, and it exists for local
// development and tests where a roster is small and a round trip is free.
//
// A directory read, not an authorization decision: it returns who exists, never
// what they may do. Any signed-in org member may call it — the same people are
// already visible in the identity provider's own UI, and hiding them here would only push
// admins back to copying ids between tabs.
func (c *ConfigurationStore) SearchOrgMembers(ctx context.Context, req *services_pb.SearchOrgMembersRequest) (*services_pb.SearchOrgMembersResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	// Reported to the console so an unconfigured directory renders as "type a
	// user id" rather than an empty, apparently-broken search.
	available := auth.OrgMembershipsEnabled()
	if !available {
		return &services_pb.SearchOrgMembersResponse{DirectoryAvailable: false}, nil
	}

	found, err := auth.ListOrgMembers(ctx, tenant.OrgId, req.GetQuery(), int(req.GetLimit()), req.GetUserIds())
	if err != nil {
		return nil, fmt.Errorf("search organization members: %w", err)
	}

	members := make([]*services_pb.OrgMember, 0, len(found))
	for _, member := range found {
		members = append(members, &services_pb.OrgMember{
			UserId:    member.UserID,
			Email:     member.Email,
			FirstName: member.FirstName,
			LastName:  member.LastName,
			ImageUrl:  member.ImageURL,
			OrgRole:   member.OrgRole,
		})
	}
	return &services_pb.SearchOrgMembersResponse{Members: members, DirectoryAvailable: true}, nil
}

func (c *ConfigurationStore) ListMyTeams(ctx context.Context, _ *services_pb.ListMyTeamsRequest) (*services_pb.ListMyTeamsResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	// Identity comes from the context, never a request parameter.
	if tenant.GetUserId() == "" {
		return &services_pb.ListMyTeamsResponse{}, nil
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"
	memberships := make([]*model_pb.TeamMembership, 0)
	for key, membership := range c.memberships {
		if strings.HasPrefix(key, prefix) && membership.GetUserId() == tenant.GetUserId() {
			memberships = append(memberships, membership)
		}
	}
	return &services_pb.ListMyTeamsResponse{Memberships: memberships}, nil
}

// stampWorkflowTeam records which team owns a service, at the moment it is
// saved. In-memory parity with the durable store: nothing happens without a user
// identity, so a service-to-service registration keeps whatever team it
// inherited rather than being reset to the default.
func (c *ConfigurationStore) stampWorkflowTeam(ctx context.Context, tenant *model_pb.TenantInfo, wf *model_pb.Workflow) error {
	if tenant.GetUserId() == "" {
		return nil
	}

	resp, err := c.ListMyTeams(ctx, &services_pb.ListMyTeamsRequest{})
	if err != nil {
		return err
	}

	isOrgAdmin := auth.RequireMinOrgRole(ctx, auth.RoleAdmin) == nil
	team, err := configs.ResolveWorkflowTeam(wf.GetTeam(), resp.GetMemberships(), isOrgAdmin)
	if err != nil {
		return err
	}
	wf.Team = team
	return nil
}

// ============================================================================
// Domains and Processor Grants
//
// In-memory parity with the durable store. Grants are keyed
// orgId/processorId/callerTeam, mirroring the durable store's
// ((org_id, processor_id), caller_team) key.
// ============================================================================

func grantKey(orgID, processorID, callerTeam string) string {
	return orgID + "/" + processorID + "/" + callerTeam
}

func (c *ConfigurationStore) GetDomain(ctx context.Context, req *services_pb.GetDomainRequest) (*services_pb.GetDomainResponse, error) {
	domainId := req.GetDomainId()
	if domainId == "" {
		return nil, status.Error(codes.InvalidArgument, "domain id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	// An unregistered domain is not an error on the permission path — it
	// resolves to the default team via configs.DomainOwner.
	domain := c.domains[tenantKey(tenant.OrgId, configs.NormalizeDomain(domainId))]
	return &services_pb.GetDomainResponse{Domain: domain}, nil
}

func (c *ConfigurationStore) ListDomains(ctx context.Context, req *services_pb.ListDomainsRequest) (*services_pb.ListDomainsResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"
	domains := make([]*model_pb.Domain, 0)
	for key, d := range c.domains {
		if strings.HasPrefix(key, prefix) {
			domains = append(domains, d)
		}
	}
	return &services_pb.ListDomainsResponse{Domains: domains}, nil
}

func (c *ConfigurationStore) PutDomain(ctx context.Context, req *services_pb.PutDomainRequest) (*services_pb.PutDomainResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	domain := req.GetDomain()
	if domain == nil {
		return nil, status.Error(codes.InvalidArgument, "domain cannot be nil")
	}
	if domain.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "domain id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	domain.Id = configs.NormalizeDomain(domain.GetId())
	domain.OwnerTeam = configs.NormalizeTeam(domain.GetOwnerTeam())

	c.mu.Lock()
	defer c.mu.Unlock()

	c.domains[tenantKey(tenant.OrgId, domain.GetId())] = domain
	return &services_pb.PutDomainResponse{Domain: domain}, nil
}

func (c *ConfigurationStore) DeleteDomain(ctx context.Context, req *services_pb.DeleteDomainRequest) (*services_pb.DeleteDomainResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	if req.GetDomainId() == "" {
		return nil, status.Error(codes.InvalidArgument, "domain id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.domains, tenantKey(tenant.OrgId, configs.NormalizeDomain(req.GetDomainId())))
	return &services_pb.DeleteDomainResponse{}, nil
}

func (c *ConfigurationStore) ListProcessorGrants(ctx context.Context, req *services_pb.ListProcessorGrantsRequest) (*services_pb.ListProcessorGrantsResponse, error) {
	processorId := req.GetProcessorId()
	if processorId == "" {
		return nil, status.Error(codes.InvalidArgument, "processor id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/" + processorId + "/"
	grants := make([]*model_pb.ProcessorGrant, 0)
	for key, g := range c.grants {
		if strings.HasPrefix(key, prefix) {
			grants = append(grants, g)
		}
	}
	return &services_pb.ListProcessorGrantsResponse{Grants: grants}, nil
}

// processorOwnerTeam returns the team that owns a processor's domain, which is
// the team authorized to share it. Must be called under c.mu.
func (c *ConfigurationStore) processorOwnerTeamLocked(orgID, processorID string) (string, string, error) {
	processor, exists := c.processors[tenantKey(orgID, processorID)]
	if !exists {
		return "", "", status.Errorf(codes.NotFound, "processor not found for id: %s", processorID)
	}
	domainID := configs.ProcessorDomain(processor)
	return configs.DomainOwner(c.domains[tenantKey(orgID, domainID)]), domainID, nil
}

// requireGrantAuthority authorizes sharing or un-sharing a processor.
//
// Any member of the team that owns the processor's domain may do it — granting
// is giving away your own team's resource, so no approval step and no admin
// role is required. The check is on the OWNING team, never the team receiving
// access; otherwise a team could grant itself anything.
func (c *ConfigurationStore) requireGrantAuthority(ctx context.Context, orgID, processorID string) (string, string, error) {
	c.mu.RLock()
	ownerTeam, domainID, err := c.processorOwnerTeamLocked(orgID, processorID)
	c.mu.RUnlock()
	if err != nil {
		return "", "", err
	}
	if err := auth.RequireTeamRole(ctx, ownerTeam, model_pb.TeamRole_TEAM_ROLE_MEMBER, c.teamRoleLookup); err != nil {
		return "", "", err
	}
	return ownerTeam, domainID, nil
}

func (c *ConfigurationStore) PutProcessorGrant(ctx context.Context, req *services_pb.PutProcessorGrantRequest) (*services_pb.PutProcessorGrantResponse, error) {
	grant := req.GetGrant()
	if grant == nil {
		return nil, status.Error(codes.InvalidArgument, "grant cannot be nil")
	}
	if grant.GetProcessorId() == "" {
		return nil, status.Error(codes.InvalidArgument, "grant processor_id cannot be empty")
	}
	if grant.GetCallerTeam() == "" {
		return nil, status.Error(codes.InvalidArgument, "grant caller_team cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	ownerTeam, domainId, err := c.requireGrantAuthority(ctx, tenant.OrgId, grant.GetProcessorId())
	if err != nil {
		return nil, err
	}

	// A team that owns the processor's domain already reaches it without a
	// grant; recording one would be a misleading no-op.
	callerTeam := configs.NormalizeTeam(grant.GetCallerTeam())
	if ownerTeam == callerTeam {
		return nil, status.Errorf(codes.InvalidArgument,
			"team %q owns domain %q; a grant for processor %q is not required",
			callerTeam, domainId, grant.GetProcessorId())
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	grantedBy := grant.GetGrantedBy()
	if grantedBy == "" {
		grantedBy = tenant.UserId
	}
	grantedAtMs := grant.GetGrantedAtMs()
	if grantedAtMs == 0 {
		grantedAtMs = time.Now().UTC().UnixMilli()
	}

	stored := &model_pb.ProcessorGrant{
		ProcessorId: grant.GetProcessorId(),
		CallerTeam:  callerTeam,
		GrantedBy:   grantedBy,
		GrantedAtMs: grantedAtMs,
	}
	c.grants[grantKey(tenant.OrgId, grant.GetProcessorId(), callerTeam)] = stored
	c.auditLog = append(c.auditLog, &model_pb.GrantAudit{
		ProcessorId: grant.GetProcessorId(),
		CallerTeam:  callerTeam,
		Action:      "granted",
		Actor:       grantedBy,
		OwnerTeam:   ownerTeam,
		DomainId:    domainId,
		AuditedAtMs: grantedAtMs,
	})
	metrics.RecordProcessorGranted()

	return &services_pb.PutProcessorGrantResponse{Grant: stored}, nil
}

func (c *ConfigurationStore) DeleteProcessorGrant(ctx context.Context, req *services_pb.DeleteProcessorGrantRequest) (*services_pb.DeleteProcessorGrantResponse, error) {
	processorId := req.GetProcessorId()
	callerTeam := req.GetCallerTeam()
	if processorId == "" || callerTeam == "" {
		return nil, status.Error(codes.InvalidArgument, "processor_id and caller_team are required")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	ownerTeam, domainId, err := c.requireGrantAuthority(ctx, tenant.OrgId, processorId)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.grants, grantKey(tenant.OrgId, processorId, configs.NormalizeTeam(callerTeam)))

	// The grant row is gone; this is now the only record that the team ever had
	// access, and of who took it away.
	c.auditLog = append(c.auditLog, &model_pb.GrantAudit{
		ProcessorId: processorId,
		CallerTeam:  configs.NormalizeTeam(callerTeam),
		Action:      "revoked",
		Actor:       tenant.GetUserId(),
		OwnerTeam:   ownerTeam,
		DomainId:    domainId,
		AuditedAtMs: time.Now().UTC().UnixMilli(),
	})
	metrics.RecordProcessorRevoked()

	return &services_pb.DeleteProcessorGrantResponse{}, nil
}

// denialKey buckets denials the same way the durable store's counter table does:
// per processor, calling team, and hour.
func denialKey(orgID, processorID, callerTeam string, at time.Time) string {
	return orgID + "/" + processorID + "/" + callerTeam + "/" + at.UTC().Truncate(time.Hour).Format(time.RFC3339)
}

// ListTeamCapabilities returns every processor a team's services may call.
// In-memory parity with the durable store.
func (c *ConfigurationStore) ListTeamCapabilities(ctx context.Context, req *services_pb.ListTeamCapabilitiesRequest) (*services_pb.ListTeamCapabilitiesResponse, error) {
	if req.GetTeamId() == "" {
		return nil, status.Error(codes.InvalidArgument, "team id cannot be empty")
	}
	teamID := configs.NormalizeTeam(req.GetTeamId())

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	prefix := tenant.OrgId + "/"
	ownedDomains := make(map[string]struct{})
	for key, domain := range c.domains {
		if strings.HasPrefix(key, prefix) && configs.DomainOwner(domain) == teamID {
			ownedDomains[configs.NormalizeDomain(domain.GetId())] = struct{}{}
		}
	}

	granted := make(map[string]*model_pb.ProcessorGrant)
	for key, grant := range c.grants {
		if strings.HasPrefix(key, prefix) && configs.NormalizeTeam(grant.GetCallerTeam()) == teamID {
			granted[grant.GetProcessorId()] = grant
		}
	}

	capabilities := make([]*services_pb.TeamCapability, 0)
	for key, proc := range c.processors {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		domainID := configs.ProcessorDomain(proc)

		// Ownership wins over a redundant grant, matching the durable store.
		if _, owns := ownedDomains[domainID]; owns {
			capabilities = append(capabilities, &services_pb.TeamCapability{
				ProcessorId: proc.GetId(),
				DomainId:    domainID,
				Access:      services_pb.CapabilityAccess_CAPABILITY_ACCESS_OWNED,
			})
			continue
		}
		if grant, ok := granted[proc.GetId()]; ok {
			capabilities = append(capabilities, &services_pb.TeamCapability{
				ProcessorId: proc.GetId(),
				DomainId:    domainID,
				Access:      services_pb.CapabilityAccess_CAPABILITY_ACCESS_GRANTED,
				GrantedBy:   grant.GetGrantedBy(),
				GrantedAtMs: grant.GetGrantedAtMs(),
			})
		}
	}

	sort.Slice(capabilities, func(i, j int) bool {
		if capabilities[i].DomainId != capabilities[j].DomainId {
			return capabilities[i].DomainId < capabilities[j].DomainId
		}
		return capabilities[i].ProcessorId < capabilities[j].ProcessorId
	})
	return &services_pb.ListTeamCapabilitiesResponse{Capabilities: capabilities}, nil
}

func (c *ConfigurationStore) RecordProcessorDenial(ctx context.Context, req *services_pb.RecordProcessorDenialRequest) (*services_pb.RecordProcessorDenialResponse, error) {
	if req.GetProcessorId() == "" || req.GetCallerTeam() == "" {
		return nil, status.Error(codes.InvalidArgument, "processor_id and caller_team are required")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now().UTC()
	key := denialKey(tenant.OrgId, req.GetProcessorId(), configs.NormalizeTeam(req.GetCallerTeam()), now)
	entry, seen := c.denials[key]
	if !seen {
		entry = &model_pb.ProcessorDenialBucket{
			ProcessorId: req.GetProcessorId(),
			CallerTeam:  configs.NormalizeTeam(req.GetCallerTeam()),
			HourMs:      now.Truncate(time.Hour).UnixMilli(),
		}
		c.denials[key] = entry
	}
	entry.Denials++
	return &services_pb.RecordProcessorDenialResponse{}, nil
}

func (c *ConfigurationStore) ListProcessorDenials(ctx context.Context, req *services_pb.ListProcessorDenialsRequest) (*services_pb.ListProcessorDenialsResponse, error) {
	if req.GetProcessorId() == "" {
		return nil, status.Error(codes.InvalidArgument, "processor id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	hours := int(req.GetHours())
	if hours <= 0 {
		hours = 24
	}
	sinceMs := time.Now().UTC().Add(-time.Duration(hours) * time.Hour).Truncate(time.Hour).UnixMilli()

	c.mu.RLock()
	defer c.mu.RUnlock()

	byTeam := make(map[string]*services_pb.ProcessorDenialSummary)
	var total int64
	prefix := tenant.OrgId + "/" + req.GetProcessorId() + "/"
	for key, bucket := range c.denials {
		if !strings.HasPrefix(key, prefix) || bucket.GetHourMs() < sinceMs {
			continue
		}
		total += bucket.GetDenials()
		summary, seen := byTeam[bucket.GetCallerTeam()]
		if !seen {
			summary = &services_pb.ProcessorDenialSummary{CallerTeam: bucket.GetCallerTeam()}
			byTeam[bucket.GetCallerTeam()] = summary
		}
		summary.Denials += bucket.GetDenials()
		if bucket.GetHourMs() > summary.LastDeniedHourMs {
			summary.LastDeniedHourMs = bucket.GetHourMs()
		}
	}

	summaries := make([]*services_pb.ProcessorDenialSummary, 0, len(byTeam))
	for _, summary := range byTeam {
		summaries = append(summaries, summary)
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].Denials != summaries[j].Denials {
			return summaries[i].Denials > summaries[j].Denials
		}
		return summaries[i].CallerTeam < summaries[j].CallerTeam
	})
	return &services_pb.ListProcessorDenialsResponse{Summaries: summaries, Total: total}, nil
}

func (c *ConfigurationStore) ListGrantAudit(ctx context.Context, req *services_pb.ListGrantAuditRequest) (*services_pb.ListGrantAuditResponse, error) {
	processorId := req.GetProcessorId()
	callerTeam := configs.NormalizeTeam(req.GetCallerTeam())

	if (processorId == "") == (req.GetCallerTeam() == "") {
		return nil, status.Error(codes.InvalidArgument,
			"exactly one of processor_id or caller_team is required")
	}

	if _, err := auth.MustGetTenant(ctx); err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	// Newest first, matching the durable store's order.
	entries := make([]*model_pb.GrantAudit, 0)
	for i := len(c.auditLog) - 1; i >= 0; i-- {
		entry := c.auditLog[i]
		if processorId != "" && entry.GetProcessorId() != processorId {
			continue
		}
		if req.GetCallerTeam() != "" && entry.GetCallerTeam() != callerTeam {
			continue
		}
		entries = append(entries, entry)
		if req.GetLimit() > 0 && len(entries) >= int(req.GetLimit()) {
			break
		}
	}
	return &services_pb.ListGrantAuditResponse{Entries: entries}, nil
}

func (c *ConfigurationStore) ListGrantsForTeam(ctx context.Context, req *services_pb.ListGrantsForTeamRequest) (*services_pb.ListGrantsForTeamResponse, error) {
	callerTeam := req.GetCallerTeam()
	if callerTeam == "" {
		return nil, status.Error(codes.InvalidArgument, "caller_team cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	normalized := configs.NormalizeTeam(callerTeam)
	prefix := tenant.OrgId + "/"
	grants := make([]*model_pb.ProcessorGrant, 0)
	for key, g := range c.grants {
		if strings.HasPrefix(key, prefix) && g.GetCallerTeam() == normalized {
			grants = append(grants, g)
		}
	}
	return &services_pb.ListGrantsForTeamResponse{Grants: grants}, nil
}

func (c *ConfigurationStore) SetConfig(ctx context.Context, req *services_pb.SetConfigRequest) (*services_pb.SetConfigResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	config := req.GetConfig()
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	for _, workflow := range config.Workflows {
		if workflow.Id == "" {
			return nil, fmt.Errorf("workflow id cannot be empty")
		}
		if err := configs.ValidateWorkflowLambdaURLs(ctx, workflow); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "%v", err)
		}
		if err := c.materializeWorkflowSecrets(ctx, workflow); err != nil {
			return nil, err
		}
	}
	for _, processor := range config.Processors {
		if processor.Id == "" {
			return nil, fmt.Errorf("processor id cannot be empty")
		}
		if err := configs.ValidateProcessorLambdaURLs(ctx, processor); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "%v", err)
		}
		if err := c.materializeProcessorSecrets(ctx, tenant, processor); err != nil {
			return nil, err
		}
	}
	for _, trigger := range config.Triggers {
		if trigger.GetTriggerId() == "" {
			return nil, fmt.Errorf("trigger id cannot be empty")
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Clear existing configs, processors, and triggers for this org
	prefix := tenant.OrgId + "/"
	for key := range c.configs {
		if strings.HasPrefix(key, prefix) {
			delete(c.configs, key)
		}
	}
	for key := range c.processors {
		if strings.HasPrefix(key, prefix) {
			delete(c.processors, key)
		}
	}
	for key := range c.triggers {
		if strings.HasPrefix(key, prefix) {
			delete(c.triggers, key)
		}
	}

	// Populate workflows
	for _, workflow := range config.Workflows {
		if workflow.Id == "" {
			return nil, fmt.Errorf("workflow id cannot be empty")
		}
		workflow.Tenant = tenant
		c.configs[tenantKey(tenant.OrgId, workflow.Id)] = workflow
	}

	// Populate processors
	for _, processor := range config.Processors {
		processor.Tenant = tenant
		c.processors[tenantKey(tenant.OrgId, processor.Id)] = processor
	}

	// Populate triggers
	for _, trigger := range config.Triggers {
		trigger.Tenant = &model_pb.TenantInfo{OrgId: tenant.OrgId, UserId: tenant.UserId}
		c.triggers[tenantKey(tenant.OrgId, trigger.GetTriggerId())] = trigger
	}

	return &services_pb.SetConfigResponse{}, nil
}

func (c *ConfigurationStore) materializeProcessorSecrets(ctx context.Context, tenant *model_pb.TenantInfo, processor *model_pb.Processor) error {
	if processor == nil {
		return nil
	}
	return c.materializeSecretValues(ctx, processor, secret.BuildManagedSecretName("wf", "processor", processor.GetId()))
}

// materializeWorkflowSecrets stores plaintext secrets of processors defined
// inline in the workflow's steps (including inline sub-workflows) and
// replaces them with references, so a saved workflow never carries a secret
// value. Each step gets its own secret name; reusing the processor ID would
// collide with a standalone processor of the same ID.
func (c *ConfigurationStore) materializeWorkflowSecrets(ctx context.Context, wf *model_pb.Workflow) error {
	return configs.WalkInlineProcessors(wf, func(path []string, p *model_pb.Processor) error {
		name := secret.BuildManagedSecretName(append([]string{"wf", "workflow", wf.GetId()}, path...)...)
		if err := c.materializeSecretValues(ctx, p, name); err != nil {
			return fmt.Errorf("workflow %q %s: %w", wf.GetId(), strings.Join(path, "/"), err)
		}
		return nil
	})
}

// materializeSecretValues replaces each plaintext secret on processor with a
// reference to the value stored under secretName.
func (c *ConfigurationStore) materializeSecretValues(ctx context.Context, processor *model_pb.Processor, secretName string) error {

	for fieldKey, sv := range processor.GetSecretConfigurationValues() {
		if err := secret.ValidateSecretValue(sv); err != nil {
			return fmt.Errorf("invalid secret_configuration_values[%q]: %w", fieldKey, err)
		}

		src, ok := sv.GetSource().(*common_pb.SecretValue_Text)
		if !ok {
			continue
		}

		if c.secretClient == nil {
			return fmt.Errorf("secret service client is required for plaintext secret field %q", fieldKey)
		}

		secretKey := secret.NormalizeSecretKey(fieldKey)
		upsertResp, err := c.secretClient.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
			Name:  secretName,
			Key:   secretKey,
			Value: src.Text,
		})
		if err != nil {
			return fmt.Errorf("persist secret for processor %q field %q: %w", processor.GetId(), fieldKey, err)
		}
		if upsertResp.GetRef() == nil {
			return fmt.Errorf("persist secret for processor %q field %q: empty ref response", processor.GetId(), fieldKey)
		}

		processor.SecretConfigurationValues[fieldKey] = &common_pb.SecretValue{
			Source: &common_pb.SecretValue_K8SSecretRef{
				K8SSecretRef: upsertResp.GetRef(),
			},
		}
	}

	return nil
}
