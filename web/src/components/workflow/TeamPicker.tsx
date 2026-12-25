import { useTeams } from '../../hooks/useTeams';

interface TeamPickerProps {
  value: string;
  onChange: (team: string) => void;
  disabled?: boolean;
}

/**
 * Picks the team that will own a service.
 *
 * It renders nothing unless the author is on two or more teams. With none, the
 * backend stamps the default team; with one, it stamps that team silently. Only
 * genuine ambiguity is worth a control — asking a solo user to choose an owner
 * is what would make this feel like enterprise software they didn't ask for.
 */
export const TeamPicker = ({ value, onChange, disabled }: TeamPickerProps) => {
  const { myTeams, loading } = useTeams();

  if (loading || myTeams.length < 2) return null;

  return (
    <div>
      <label className="mb-1 block text-sm font-medium text-slate-700">Owning team</label>
      <select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        disabled={disabled}
        className="h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
      >
        <option value="">Select a team…</option>
        {myTeams.map((membership) => (
          <option key={membership.teamId} value={membership.teamId}>
            {membership.teamId}
          </option>
        ))}
      </select>
      <p className="mt-1 text-xs text-slate-500">
        Decides which processors this service may call. You belong to {myTeams.length} teams, so
        it can't be inferred.
      </p>
    </div>
  );
};
