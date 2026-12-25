import { Link } from 'react-router-dom';
import { ExternalLink, ShieldAlert } from 'lucide-react';
import { PATHS } from '../../routes/paths';

/** The parts of a permission denial worth rendering as something other than prose. */
export interface PermissionDenial {
  callerTeam: string;
  processorId: string;
  domainId: string;
  ownerTeam: string;
  /** User ids of people who can grant. Empty when the roster was unreadable. */
  contacts: string[];
}

// Matches the message built by configs.CheckProcessorAccess. Coupled to that
// wording on purpose: the alternative is threading structured detail through
// step output payloads, and the cost of drift here is a plain error banner
// instead of a rich one — never a wrong or missing error.
const DENIAL_RE =
  /team "([^"]+)" is not granted access to processor "([^"]+)" in domain "([^"]+)", owned by team "([^"]+)"/;
const CONTACTS_RE = /can grant access: ([^.]+)\./;

/**
 * Recognizes a cross-team permission denial in a step's error text.
 *
 * Returns null for anything else, so an unrecognized error still renders
 * through the normal error banner rather than disappearing.
 */
export function parsePermissionDenial(
  error: string | undefined
): PermissionDenial | null {
  if (!error) return null;
  const match = DENIAL_RE.exec(error);
  if (!match) return null;

  const contactsMatch = CONTACTS_RE.exec(error);
  const contacts = contactsMatch
    ? contactsMatch[1]
        .split(/,\s*|\s+and\s+/)
        .map((name) => name.trim())
        // "and 3 more" is a count, not a person.
        .filter((name) => name && !/^\d+\s+more$/.test(name))
    : [];

  return {
    callerTeam: match[1],
    processorId: match[2],
    domainId: match[3],
    ownerTeam: match[4],
    contacts,
  };
}

/**
 * Renders a permission denial as something the reader can act on.
 *
 * A denial is the one step failure whose fix is entirely outside the workflow —
 * someone on another team has to grant access. Showing the error text alone
 * leaves the reader knowing they are blocked without knowing where to go, so
 * this states who owns the processor, who can unblock it, and links straight to
 * the page where that happens.
 */
export const PermissionDeniedNotice = ({
  denial,
}: {
  denial: PermissionDenial;
}) => (
  <div className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-3">
    <div className="flex items-start gap-2">
      <ShieldAlert size={14} className="mt-0.5 shrink-0 text-amber-600" />
      <div className="min-w-0 flex-1">
        <p className="text-xs font-semibold text-amber-900">Access denied</p>
        <p className="mt-1 text-xs text-amber-900">
          This service is owned by{' '}
          <span className="font-medium">{denial.callerTeam}</span>, which cannot
          call <span className="font-medium">{denial.processorId}</span> — it
          lives in domain <span className="font-medium">{denial.domainId}</span>
          , owned by <span className="font-medium">{denial.ownerTeam}</span>.
        </p>

        {denial.contacts.length > 0 && (
          <p className="mt-2 text-xs text-amber-900">
            Any member of{' '}
            <span className="font-medium">{denial.ownerTeam}</span> can grant
            access:{' '}
            <span className="font-medium">{denial.contacts.join(', ')}</span>
          </p>
        )}

        <Link
          to={PATHS.PROCESSOR_DETAIL(denial.processorId)}
          className="mt-2 inline-flex items-center gap-1 text-xs font-medium text-amber-900 underline hover:text-amber-700"
        >
          Open {denial.processorId} → Access
          <ExternalLink size={12} className="shrink-0" />
        </Link>
      </div>
    </div>
  </div>
);
