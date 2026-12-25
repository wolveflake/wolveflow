// Teams and domains are wolveflow-managed. The identity provider stays authoritative for user
// identity, org membership, and org roles — a `userId` here is always the identity provider's
// subject (`user_...`), which is the join key back to the identity provider.

export type TeamRole =
  | 'TEAM_ROLE_UNSPECIFIED'
  | 'TEAM_ROLE_MEMBER'
  | 'TEAM_ROLE_ADMIN';

export interface Team {
  id: string;
  name?: string;
  description?: string;
}

export interface TeamMembership {
  teamId: string;
  /** Identity-provider subject. Never an email or display name. */
  userId: string;
  role?: TeamRole;
}

/** One person in the identity provider, as shown in a picker. */
export interface OrgMember {
  /** Identity-provider subject — the only value the permission system stores. */
  userId: string;
  email?: string;
  firstName?: string;
  lastName?: string;
  imageUrl?: string;
  orgRole?: string;
}

/** Display name for a member, falling back through to the raw id. */
export function memberLabel(member: OrgMember): string {
  const name = [member.firstName, member.lastName].filter(Boolean).join(' ').trim();
  return name || member.email || member.userId;
}

export interface ProcessorGrant {
  processorId: string;
  /** The team permitted to call the processor. */
  callerTeam: string;
  /** Identity-provider subject of whoever granted it. */
  grantedBy?: string;
  grantedAtMs?: string;
}

/**
 * One immutable record of access being given or taken away.
 *
 * ProcessorGrant holds only what currently exists, so a revocation erases the
 * evidence. These entries are never updated or deleted.
 */
export interface GrantAudit {
  processorId: string;
  callerTeam: string;
  /** "granted" or "revoked". */
  action: string;
  actor: string;
  /** The owning team at the time of the action, not resolved on read. */
  ownerTeam: string;
  domainId: string;
  auditedAtMs?: string;
}

/**
 * A service that references a processor.
 *
 * hasAccess separates services that would break from ones already broken, so a
 * revoke can be judged on what it actually costs.
 */
/** One calling team's denials on a processor over the reporting window. */
export type CapabilityAccess =
  | 'CAPABILITY_ACCESS_UNSPECIFIED'
  | 'CAPABILITY_ACCESS_OWNED'
  | 'CAPABILITY_ACCESS_GRANTED';

/** One processor a team's services may call, and why. */
export interface TeamCapability {
  processorId: string;
  domainId: string;
  access?: CapabilityAccess;
  grantedBy?: string;
  grantedAtMs?: string;
}

export interface ProcessorDenialSummary {
  callerTeam: string;
  denials?: string;
  lastDeniedHourMs?: string;
}

export interface WorkflowReference {
  workflowCfgId: string;
  name?: string;
  team?: string;
  hasAccess?: boolean;
}

export interface Domain {
  id: string;
  name?: string;
  description?: string;
  ownerTeam?: string;
}

export const TEAM_ROLE_LABELS: Record<TeamRole, string> = {
  TEAM_ROLE_UNSPECIFIED: 'Unknown',
  TEAM_ROLE_MEMBER: 'Member',
  TEAM_ROLE_ADMIN: 'Admin',
};

/**
 * Whether the org has crossed from "domains are folders" into "domains carry
 * permissions".
 *
 * Permissions engage only when two teams own domains: while every domain has
 * the same owner, every service is in that team, every owner check matches, and
 * no grant is ever consulted. So a solo user — or a 20-person company grouping
 * 200 processors into `identity` / `payments` / `billing` under one team —
 * should never be shown a grant, an Access tab, or a team picker.
 */
export function permissionsAreActive(domains: Domain[]): boolean {
  const owners = new Set(
    domains.map((domain) => (domain.ownerTeam || 'default').trim().toLowerCase())
  );
  return owners.size > 1;
}
