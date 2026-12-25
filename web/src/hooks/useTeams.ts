import { useCallback, useEffect, useState } from 'react';
import { teamsAPI } from '../api/teams';
import { permissionsAreActive } from '../types/team';
import type { Domain, Team, TeamMembership } from '../types/team';

interface TeamsState {
  teams: Team[];
  domains: Domain[];
  myTeams: TeamMembership[];
  loading: boolean;
  error: string | null;
}

const EMPTY: TeamsState = {
  teams: [],
  domains: [],
  myTeams: [],
  loading: true,
  error: null,
};

/**
 * Loads the org's teams and domains plus the caller's own memberships.
 *
 * All three come from one place because callers almost always need them
 * together: whether to show the permission surface at all depends on the
 * domains, and what to preselect in a team picker depends on the memberships.
 */
export const useTeams = () => {
  const [state, setState] = useState<TeamsState>(EMPTY);

  const refresh = useCallback(async () => {
    setState((prev) => ({ ...prev, loading: true, error: null }));
    try {
      const [teamsResp, domainsResp, myTeamsResp] = await Promise.all([
        teamsAPI.list(),
        teamsAPI.listDomains(),
        teamsAPI.listMyTeams(),
      ]);
      setState({
        teams: teamsResp.teams ?? [],
        domains: domainsResp.domains ?? [],
        myTeams: myTeamsResp.memberships ?? [],
        loading: false,
        error: null,
      });
    } catch (err) {
      setState((prev) => ({
        ...prev,
        loading: false,
        error: err instanceof Error ? err.message : 'Failed to load teams',
      }));
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const createTeam = useCallback(
    async (team: Team) => {
      const resp = await teamsAPI.create(team);
      await refresh();
      return resp.team;
    },
    [refresh]
  );

  const deleteTeam = useCallback(
    async (teamId: string) => {
      await teamsAPI.delete(teamId);
      await refresh();
    },
    [refresh]
  );

  const putMember = useCallback(
    async (membership: TeamMembership) => {
      await teamsAPI.putMember(membership);
      await refresh();
    },
    [refresh]
  );

  const removeMember = useCallback(
    async (teamId: string, userId: string) => {
      await teamsAPI.deleteMember(teamId, userId);
      await refresh();
    },
    [refresh]
  );

  const putDomain = useCallback(
    async (domain: Domain) => {
      await teamsAPI.putDomain(domain);
      await refresh();
    },
    [refresh]
  );

  const deleteDomain = useCallback(
    async (domainId: string) => {
      await teamsAPI.deleteDomain(domainId);
      await refresh();
    },
    [refresh]
  );

  return {
    ...state,
    // True only once two teams own domains. Until then the org is using
    // domains as folders and no permission control should be shown.
    permissionsActive: permissionsAreActive(state.domains),
    refresh,
    createTeam,
    deleteTeam,
    putMember,
    removeMember,
    putDomain,
    deleteDomain,
  };
};
