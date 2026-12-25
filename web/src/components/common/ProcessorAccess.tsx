import { useCallback, useEffect, useMemo, useState } from 'react';
import { Ban, History, ShieldCheck, Trash2, Users } from 'lucide-react';
import { teamsAPI } from '../../api/teams';
import { useTeams } from '../../hooks/useTeams';
import type {
  GrantAudit,
  ProcessorDenialSummary,
  ProcessorGrant,
  WorkflowReference,
} from '../../types/team';
import { Button } from './Button';

interface ProcessorAccessProps {
  processorId: string;
  /** The processor's domain. Empty means the default domain. */
  domain?: string;
}

const INPUT_CLASS =
  'h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]';

/**
 * Who may call this processor.
 *
 * Renders nothing while the org has one owning team: in that state every
 * service already reaches every processor, so a grant list would be a control
 * with no effect. It appears the moment a second team owns a domain.
 */
export const ProcessorAccess = ({
  processorId,
  domain,
}: ProcessorAccessProps) => {
  const { teams, domains, permissionsActive } = useTeams();

  const [grants, setGrants] = useState<ProcessorGrant[]>([]);
  const [history, setHistory] = useState<GrantAudit[]>([]);
  const [callers, setCallers] = useState<WorkflowReference[]>([]);
  const [denials, setDenials] = useState<ProcessorDenialSummary[]>([]);
  const [showHistory, setShowHistory] = useState(false);
  const [addTeam, setAddTeam] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const domainId = (domain || 'default').trim().toLowerCase();
  const ownerTeam = useMemo(() => {
    const match = domains.find((d) => d.id.trim().toLowerCase() === domainId);
    return (match?.ownerTeam || 'default').trim().toLowerCase();
  }, [domains, domainId]);

  const load = useCallback(async () => {
    try {
      const [grantsResp, auditResp, callersResp, denialsResp] =
        await Promise.all([
          teamsAPI.listGrants(processorId),
          teamsAPI.listGrantAudit(processorId),
          teamsAPI.listCallers(processorId),
          teamsAPI.listDenials(processorId),
        ]);
      setGrants(grantsResp.grants ?? []);
      setHistory(auditResp.entries ?? []);
      setCallers(callersResp.workflows ?? []);
      setDenials(denialsResp.summaries ?? []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load access');
    }
  }, [processorId]);

  useEffect(() => {
    if (permissionsActive) void load();
  }, [permissionsActive, load]);

  const handleGrantTeam = useCallback(
    async (callerTeam: string) => {
      if (!callerTeam) return;
      setBusy(true);
      setError(null);
      try {
        await teamsAPI.putGrant({ processorId, callerTeam });
        setAddTeam('');
        await load();
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to grant access');
      } finally {
        setBusy(false);
      }
    },
    [processorId, load]
  );

  const handleGrant = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      await handleGrantTeam(addTeam);
    },
    [addTeam, handleGrantTeam]
  );

  const handleRevoke = useCallback(
    async (callerTeam: string) => {
      // Name the services that actually break, rather than warning in the
      // abstract. Only callers that currently have access are at risk; ones
      // already failing lose nothing.
      const breaking = callers.filter(
        (caller) => caller.team === callerTeam && caller.hasAccess
      );
      const detail = breaking.length
        ? `\n\nThese ${breaking.length === 1 ? 'service breaks' : 'services break'} on their next step:\n` +
          breaking
            .map((caller) => `  • ${caller.name || caller.workflowCfgId}`)
            .join('\n')
        : '\n\nNo service owned by that team currently calls this processor.';

      if (!confirm(`Revoke ${callerTeam}'s access?${detail}`)) return;
      setError(null);
      try {
        await teamsAPI.deleteGrant(processorId, callerTeam);
        await load();
      } catch (err) {
        setError(
          err instanceof Error ? err.message : 'Failed to revoke access'
        );
      }
    },
    [processorId, load, callers]
  );

  if (!permissionsActive) return null;

  // The owning team reaches the processor without a grant, and granting it one
  // is rejected by the backend, so it is never offered here.
  const grantable = teams.filter(
    (team) =>
      team.id !== ownerTeam &&
      !grants.some((grant) => grant.callerTeam === team.id)
  );

  return (
    <div className="divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white shadow-sm">
      <div className="px-5 py-4">
        <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-900">
          <ShieldCheck size={16} className="text-slate-400" />
          Access
        </h2>
        <p className="mt-1 text-xs text-slate-500">
          Owned by <span className="font-medium">{ownerTeam}</span> via domain{' '}
          <span className="font-medium">{domainId}</span>. Its own services need
          no grant.
        </p>
        {error && <p className="mt-2 text-xs text-red-600">{error}</p>}
      </div>

      <div className="px-5 py-4">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-slate-400">
          Granted teams
        </h3>
        {grants.length === 0 ? (
          <p className="mt-2 text-xs text-slate-500">
            No other team can call this processor.
          </p>
        ) : (
          <ul className="mt-2 divide-y divide-slate-100">
            {grants.map((grant) => (
              <li
                key={grant.callerTeam}
                className="flex items-center justify-between py-2"
              >
                <div>
                  <span className="font-mono text-xs text-slate-900">
                    {grant.callerTeam}
                  </span>
                  {grant.grantedBy && (
                    <span className="ml-3 font-mono text-[10px] text-slate-400">
                      granted by {grant.grantedBy}
                    </span>
                  )}
                </div>
                <Button
                  variant="secondary"
                  icon={Trash2}
                  onClick={() => void handleRevoke(grant.callerTeam)}
                  title="Revoke access"
                />
              </li>
            ))}
          </ul>
        )}

        {grantable.length > 0 && (
          <form
            onSubmit={handleGrant}
            className="mt-4 flex flex-wrap items-end gap-3"
          >
            <div className="min-w-[12rem] flex-1">
              <label className="mb-1 block text-xs font-medium text-slate-700">
                Grant to team
              </label>
              <select
                value={addTeam}
                onChange={(e) => setAddTeam(e.target.value)}
                className={INPUT_CLASS}
                required
              >
                <option value="">Select a team…</option>
                {grantable.map((team) => (
                  <option key={team.id} value={team.id}>
                    {team.id}
                  </option>
                ))}
              </select>
            </div>
            <Button type="submit" loading={busy} loadingText="Granting...">
              Grant
            </Button>
          </form>
        )}

        <p className="mt-3 text-xs text-slate-500">
          Any member of <span className="font-medium">{ownerTeam}</span> can
          grant or revoke here.
        </p>
      </div>

      {denials.length > 0 && (
        <div className="bg-amber-50 px-5 py-4">
          <h3 className="flex items-center gap-1 text-xs font-semibold text-amber-900">
            <Ban size={14} className="text-amber-600" />
            Denied in the last 24 hours
          </h3>
          <ul className="mt-2 space-y-1">
            {denials.map((denial) => {
              // The owning team already reaches this processor, so a team
              // appearing here is always one grant away from working.
              const grantable = teams.some(
                (team) => team.id === denial.callerTeam
              );
              return (
                <li
                  key={denial.callerTeam}
                  className="flex items-center justify-between gap-3 text-xs"
                >
                  <span className="text-amber-900">
                    <span className="font-medium">{denial.callerTeam}</span>
                    <span className="ml-2 text-amber-700">
                      {denial.denials ?? 0} blocked{' '}
                      {Number(denial.denials ?? 0) === 1 ? 'call' : 'calls'}
                    </span>
                  </span>
                  {grantable &&
                    !grants.some((g) => g.callerTeam === denial.callerTeam) && (
                      <Button
                        variant="secondary"
                        loading={busy}
                        onClick={() => void handleGrantTeam(denial.callerTeam)}
                      >
                        Grant
                      </Button>
                    )}
                </li>
              );
            })}
          </ul>
          <p className="mt-2 text-[10px] text-amber-700">
            Counts are approximate and bucketed by hour.
          </p>
        </div>
      )}

      {callers.length > 0 && (
        <div className="px-5 py-4">
          <h3 className="flex items-center gap-1 text-xs font-semibold uppercase tracking-wider text-slate-400">
            <Users size={14} className="text-slate-400" />
            Called by {callers.length}{' '}
            {callers.length === 1 ? 'service' : 'services'}
          </h3>
          <ul className="mt-2 space-y-1">
            {callers.map((caller) => (
              <li
                key={caller.workflowCfgId}
                className="flex items-baseline justify-between gap-3 text-xs"
              >
                <span className="text-slate-700">
                  {caller.name || caller.workflowCfgId}
                  <span className="ml-2 font-mono text-slate-400">
                    {caller.team}
                  </span>
                </span>
                <span
                  className={
                    caller.hasAccess
                      ? 'shrink-0 text-emerald-700'
                      : 'shrink-0 font-medium text-amber-700'
                  }
                >
                  {caller.hasAccess ? 'has access' : 'no access'}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {history.length > 0 && (
        <div className="px-5 py-4">
          <button
            onClick={() => setShowHistory((prev) => !prev)}
            className="flex items-center gap-1 text-xs font-medium text-slate-600 hover:text-slate-900"
            aria-expanded={showHistory}
          >
            <History size={14} className="text-slate-400" />
            Access history ({history.length})
          </button>

          {showHistory && (
            <ul className="mt-3 space-y-2">
              {history.map((entry, i) => (
                <li
                  key={`${entry.auditedAtMs}-${entry.callerTeam}-${i}`}
                  className="flex items-baseline justify-between gap-3 text-xs"
                >
                  <span className="text-slate-700">
                    <span
                      className={
                        entry.action === 'revoked'
                          ? 'font-medium text-amber-700'
                          : 'font-medium text-emerald-700'
                      }
                    >
                      {entry.action}
                    </span>{' '}
                    <span className="font-medium">{entry.callerTeam}</span> by{' '}
                    <span className="font-mono text-slate-500">
                      {entry.actor || 'unknown'}
                    </span>
                  </span>
                  <span className="shrink-0 text-slate-400">
                    {entry.auditedAtMs
                      ? new Date(Number(entry.auditedAtMs)).toLocaleString()
                      : ''}
                  </span>
                </li>
              ))}
            </ul>
          )}
          <p className="mt-2 text-[10px] text-slate-400">
            Append-only. Revoking access adds an entry rather than removing one.
          </p>
        </div>
      )}
    </div>
  );
};
