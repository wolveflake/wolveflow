import { apiClient } from './client';
import type {
  Domain,
  GrantAudit,
  OrgMember,
  ProcessorDenialSummary,
  ProcessorGrant,
  Team,
  TeamCapability,
  TeamMembership,
  WorkflowReference,
} from '../types/team';

export const teamsAPI = {
  // GET /v1/teams
  list: async (): Promise<{ teams?: Team[] }> => {
    return apiClient.get<{ teams?: Team[] }>('/teams');
  },

  // GET /v1/teams/{team_id}
  get: async (teamId: string): Promise<{ team: Team }> => {
    return apiClient.get<{ team: Team }>(`/teams/${teamId}`);
  },

  // POST /v1/teams — the creator becomes the team's first admin.
  create: async (team: Team): Promise<{ team: Team }> => {
    return apiClient.post<{ team: Team }>('/teams', { team });
  },

  // DELETE /v1/teams/{team_id}
  delete: async (teamId: string): Promise<{}> => {
    return apiClient.delete<{}>(`/teams/${teamId}`);
  },

  // GET /v1/teams/{team_id}/members
  listMembers: async (teamId: string): Promise<{ members?: TeamMembership[] }> => {
    return apiClient.get<{ members?: TeamMembership[] }>(`/teams/${teamId}/members`);
  },

  // POST /v1/teams/{team_id}/members
  putMember: async (membership: TeamMembership): Promise<{ membership: TeamMembership }> => {
    return apiClient.post<{ membership: TeamMembership }>(
      `/teams/${membership.teamId}/members`,
      { membership }
    );
  },

  // DELETE /v1/teams/{team_id}/members/{user_id}
  deleteMember: async (teamId: string, userId: string): Promise<{}> => {
    return apiClient.delete<{}>(`/teams/${teamId}/members/${userId}`);
  },

  // GET /v1/teams/{team_id}/capabilities — everything this team may call, and
  // whether it comes from owning the domain or from a grant.
  listCapabilities: async (teamId: string): Promise<{ capabilities?: TeamCapability[] }> => {
    return apiClient.get<{ capabilities?: TeamCapability[] }>(`/teams/${teamId}/capabilities`);
  },

  // GET /v1/org/members — searches the identity provider's directory. Search is evaluated
  // server-side so it works at any org size.
  searchOrgMembers: async (
    query: string
  ): Promise<{ members?: OrgMember[]; directoryAvailable?: boolean }> => {
    const params = query ? `?query=${encodeURIComponent(query)}` : '';
    return apiClient.get<{ members?: OrgMember[]; directoryAvailable?: boolean }>(
      `/org/members${params}`
    );
  },

  // Resolve specific user ids to people, so a roster stored as ids can be
  // rendered as names.
  resolveOrgMembers: async (
    userIds: string[]
  ): Promise<{ members?: OrgMember[]; directoryAvailable?: boolean }> => {
    if (userIds.length === 0) return { members: [] };
    const params = userIds.map((id) => `userIds=${encodeURIComponent(id)}`).join('&');
    return apiClient.get<{ members?: OrgMember[]; directoryAvailable?: boolean }>(
      `/org/members?${params}`
    );
  },

  // GET /v1/me/teams — the caller's own memberships. Takes no user id: the
  // identity comes from the token, so no signed-in user can enumerate another
  // user's teams.
  listMyTeams: async (): Promise<{ memberships?: TeamMembership[] }> => {
    return apiClient.get<{ memberships?: TeamMembership[] }>('/me/teams');
  },

  // GET /v1/processors/{processor_id}/grants
  listGrants: async (processorId: string): Promise<{ grants?: ProcessorGrant[] }> => {
    return apiClient.get<{ grants?: ProcessorGrant[] }>(`/processors/${processorId}/grants`);
  },

  // POST /v1/processors/{processor_id}/grants — any member of the team that
  // owns the processor's domain may call this.
  putGrant: async (grant: ProcessorGrant): Promise<{ grant: ProcessorGrant }> => {
    return apiClient.post<{ grant: ProcessorGrant }>(
      `/processors/${grant.processorId}/grants`,
      { grant }
    );
  },

  // DELETE /v1/processors/{processor_id}/grants/{caller_team}
  deleteGrant: async (processorId: string, callerTeam: string): Promise<{}> => {
    return apiClient.delete<{}>(`/processors/${processorId}/grants/${callerTeam}`);
  },

  // GET /v1/processors/{processor_id}/grant-audit — append-only history.
  listGrantAudit: async (processorId: string): Promise<{ entries?: GrantAudit[] }> => {
    return apiClient.get<{ entries?: GrantAudit[] }>(`/processors/${processorId}/grant-audit`);
  },

  // GET /v1/processors/{processor_id}/callers — who calls this, and who would
  // break if access changed.
  listCallers: async (processorId: string): Promise<{ workflows?: WorkflowReference[] }> => {
    return apiClient.get<{ workflows?: WorkflowReference[] }>(`/processors/${processorId}/callers`);
  },

  // GET /v1/processors/{processor_id}/denials — which teams are being refused,
  // and how often. This is how a missing grant becomes visible.
  listDenials: async (
    processorId: string
  ): Promise<{ summaries?: ProcessorDenialSummary[]; total?: string }> => {
    return apiClient.get<{ summaries?: ProcessorDenialSummary[]; total?: string }>(
      `/processors/${processorId}/denials`
    );
  },

  // GET /v1/domains
  listDomains: async (): Promise<{ domains?: Domain[] }> => {
    return apiClient.get<{ domains?: Domain[] }>('/domains');
  },

  // POST /v1/domains
  putDomain: async (domain: Domain): Promise<{ domain: Domain }> => {
    return apiClient.post<{ domain: Domain }>('/domains', { domain });
  },

  // DELETE /v1/domains/{domain_id}
  deleteDomain: async (domainId: string): Promise<{}> => {
    return apiClient.delete<{}>(`/domains/${domainId}`);
  },
};
