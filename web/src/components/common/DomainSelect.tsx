import { useEffect, useId, useMemo, useState } from 'react';
import { teamsAPI } from '../../api/teams';
import type { Domain } from '../../types/team';

interface DomainSelectProps {
  value: string;
  onChange: (domain: string) => void;
  className?: string;
  disabled?: boolean;
}

const normalize = (value?: string) => (value || '').trim().toLowerCase();

/**
 * Picks the domain a processor belongs to.
 *
 * Free text backed by a datalist rather than a dropdown, because a domain does
 * not have to exist before a processor names one: an unregistered domain
 * resolves to the default team, so typing "payments" is valid on its own and
 * only starts meaning something once a team claims that name. Forcing domain
 * creation first would put a setup step in front of what is mostly a label.
 */
export const DomainSelect = ({
  value,
  onChange,
  className,
  disabled,
}: DomainSelectProps) => {
  const [domains, setDomains] = useState<Domain[]>([]);
  // Datalists are addressed by id, so a hardcoded one would collide if this
  // component ever appeared twice on a page.
  const listId = useId();

  // Only the domain list is needed here. useTeams would also fetch teams and
  // the caller's memberships — two requests this component never reads.
  useEffect(() => {
    teamsAPI
      .listDomains()
      .then((resp) => setDomains(resp.domains ?? []))
      .catch(() => setDomains([]));
  }, []);

  const selected = useMemo(
    () => domains.find((domain) => normalize(domain.id) === normalize(value)),
    [domains, value]
  );
  const owner = normalize(selected?.ownerTeam) || 'default';

  return (
    <>
      <input
        type="text"
        list={listId}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="default"
        className={className}
        disabled={disabled}
      />
      {/* Value only, no text content: browsers disagree about whether an
          option's label or its value is inserted on selection, and a label like
          "owned by payments" being written into the field would silently set a
          domain nobody meant. Ownership is shown below instead. */}
      <datalist id={listId}>
        {domains.map((domain) => (
          <option key={domain.id} value={domain.id} />
        ))}
      </datalist>

      {/* The consequence of the choice, not just a description of the field:
          putting a processor in a team-owned domain is what restricts who may
          call it, and that is worth seeing before saving. */}
      {normalize(value) === '' ? (
        <p className="mt-1 text-xs text-slate-500">
          Groups this processor with related ones. Empty means the default
          domain — callable by every service.
        </p>
      ) : owner === 'default' ? (
        <p className="mt-1 text-xs text-slate-500">
          {selected
            ? 'This domain has no owning team, so every service can call this processor.'
            : 'New domain. It has no owning team yet, so every service can call this processor.'}
        </p>
      ) : (
        <p className="mt-1 text-xs text-amber-700">
          Owned by <span className="font-medium">{owner}</span> — only that
          team's services can call this processor unless they grant access.
        </p>
      )}
    </>
  );
};
