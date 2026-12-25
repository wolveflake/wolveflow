import { useCallback, useEffect, useRef, useState } from 'react';
import { Search, UserPlus } from 'lucide-react';
import { teamsAPI } from '../../api/teams';
import { memberLabel } from '../../types/team';
import type { OrgMember } from '../../types/team';

interface MemberSearchProps {
  /** User ids already on the team; excluded from results. */
  exclude: string[];
  onSelect: (member: OrgMember) => void;
  disabled?: boolean;
  placeholder?: string;
}

const INPUT_CLASS =
  'h-9 w-full rounded-md border border-slate-300 pl-9 pr-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]';

/**
 * Type a name or email, click a person to add them.
 *
 * Search runs on the server against the identity provider, so it works whether the org has
 * eight people or eight thousand — filtering a locally-cached roster would
 * quietly stop working somewhere in between.
 *
 * When the identity-provider key is not configured the directory is unavailable,
 * and this degrades to a plain user-id field rather than showing an empty
 * search that looks broken.
 */
export const MemberSearch = ({
  exclude,
  onSelect,
  disabled,
  placeholder,
}: MemberSearchProps) => {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<OrgMember[]>([]);
  const [directoryAvailable, setDirectoryAvailable] = useState(true);
  const [loading, setLoading] = useState(false);
  const [open, setOpen] = useState(false);

  // Guards against a slow early request landing after a faster later one and
  // repainting the list with stale results.
  const requestSeq = useRef(0);

  const search = useCallback(async (term: string) => {
    const seq = ++requestSeq.current;
    setLoading(true);
    try {
      const resp = await teamsAPI.searchOrgMembers(term);
      if (seq !== requestSeq.current) return;
      setDirectoryAvailable(resp.directoryAvailable !== false);
      setResults(resp.members ?? []);
    } catch {
      if (seq !== requestSeq.current) return;
      setResults([]);
    } finally {
      if (seq === requestSeq.current) setLoading(false);
    }
  }, []);

  // Debounced so typing a name is one request, not one per keystroke.
  useEffect(() => {
    if (!open) return;
    const timer = setTimeout(() => void search(query), 200);
    return () => clearTimeout(timer);
  }, [query, open, search]);

  const excluded = new Set(exclude);
  const visible = results.filter((member) => !excluded.has(member.userId));

  if (!directoryAvailable) {
    return (
      <div>
        <label className="mb-1 block text-sm font-medium text-slate-700">
          User ID
        </label>
        <input
          type="text"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && query.trim()) {
              e.preventDefault();
              onSelect({ userId: query.trim() });
              setQuery('');
            }
          }}
          placeholder="user_2abc..."
          disabled={disabled}
          className="h-9 w-full rounded-md border border-slate-300 px-3 text-sm focus:border-[var(--wf-accent)] focus:ring-2 focus:ring-[var(--wf-accent)]"
        />
        <p className="mt-1 text-xs text-slate-500">
          Directory search is unavailable, so enter the user ID from your identity provider directly.
        </p>
      </div>
    );
  }

  return (
    <div className="relative">
      <label className="mb-1 block text-sm font-medium text-slate-700">
        Add a person
      </label>
      <div className="relative">
        <Search
          size={14}
          className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-400"
        />
        <input
          type="text"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onFocus={() => setOpen(true)}
          // Delayed so a click on a result registers before the list unmounts.
          onBlur={() => setTimeout(() => setOpen(false), 150)}
          placeholder={placeholder || 'Search by name or email…'}
          disabled={disabled}
          className={INPUT_CLASS}
        />
      </div>

      {open && (
        <div className="absolute z-10 mt-1 max-h-64 w-full overflow-y-auto rounded-md border border-slate-200 bg-white shadow-lg">
          {loading && visible.length === 0 ? (
            <p className="px-3 py-2 text-xs text-slate-400">Searching…</p>
          ) : visible.length === 0 ? (
            <p className="px-3 py-2 text-xs text-slate-400">
              {query ? 'No matching people.' : 'No one left to add.'}
            </p>
          ) : (
            <ul>
              {visible.map((member) => (
                <li key={member.userId}>
                  <button
                    type="button"
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => {
                      onSelect(member);
                      setQuery('');
                    }}
                    className="flex w-full items-center gap-3 px-3 py-2 text-left hover:bg-slate-50"
                  >
                    {member.imageUrl ? (
                      <img
                        src={member.imageUrl}
                        alt=""
                        className="h-7 w-7 shrink-0 rounded-full object-cover"
                      />
                    ) : (
                      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-slate-100 text-slate-400">
                        <UserPlus size={14} />
                      </span>
                    )}
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm text-slate-900">
                        {memberLabel(member)}
                      </span>
                      {member.email && member.email !== memberLabel(member) && (
                        <span className="block truncate text-xs text-slate-500">
                          {member.email}
                        </span>
                      )}
                    </span>
                    {member.orgRole && (
                      <span className="shrink-0 text-[10px] uppercase tracking-wide text-slate-400">
                        {member.orgRole}
                      </span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
};
