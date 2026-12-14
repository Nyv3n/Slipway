// Members, deploy tokens and accounts: API shapes and pure helpers (unit-tested).

import type { Role } from './account';

export interface Member {
  id: number;
  email: string;
  name: string;
  role: Role;
  /** Invited by email; becomes a member at the person's first sign-in. */
  pending: boolean;
  disabled: boolean;
  added_by: string;
  added_at: string;
  expires_at?: string;
}

export type TokenScope = 'read' | 'publish';

export interface DeployToken {
  id: number;
  name: string;
  hint: string;
  scope: TokenScope;
  created_by: string;
  created_at: string;
  expires_at: string;
  last_used_at?: string;
}

export interface NewDeployToken extends DeployToken {
  /** The secret, shown once. */
  token: string;
}

const enc = encodeURIComponent;

export const membersPath = (project: string) => `/projects/${enc(project)}/members`;
export const memberPath = (project: string, id: number) => `${membersPath(project)}/${id}`;

/** memberCandidatesPath is one page of allow-listed people who can be added to the project (maintainers). */
export function memberCandidatesPath(project: string, query: string, limit: number, cursor: string | null): string {
  const q = new URLSearchParams({ q: query, limit: String(limit) });
  if (cursor) q.set('cursor', cursor);
  return `/projects/${enc(project)}/member-candidates?${q.toString()}`;
}

/** MemberCandidate is a person on the allow-list who is not a member yet; name is empty before the first sign-in. */
export interface MemberCandidate {
  email: string;
  name: string;
}
export const deployTokensPath = (project: string) => `/projects/${enc(project)}/deploy-tokens`;
export const deployTokenPath = (project: string, id: number) => `${deployTokensPath(project)}/${id}`;

/** activeMaintainers counts maintainers who can act (not pending, not disabled). */
export function activeMaintainers(members: readonly Member[]): number {
  return members.filter((m) => m.role === 'maintainer' && !m.pending && !m.disabled).length;
}

/** isLastMaintainer: the server refuses to demote or remove the last active maintainer. */
export function isLastMaintainer(members: readonly Member[], m: Member): boolean {
  return m.role === 'maintainer' && !m.pending && !m.disabled && activeMaintainers(members) <= 1;
}

/** sortMembers: maintainers first, then by name or email; pending invitations last. */
export function sortMembers(members: readonly Member[]): Member[] {
  const key = (m: Member) => (m.name || m.email).toLowerCase();
  return [...members].sort(
    (a, b) =>
      Number(a.pending) - Number(b.pending) ||
      Number(a.role !== 'maintainer') - Number(b.role !== 'maintainer') ||
      key(a).localeCompare(key(b)),
  );
}

/** validEmail is a light client-side check; the server validates for real. */
export function validEmail(s: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s.trim());
}

/** daysLeft until an ISO date, rounded down, never negative. */
export function daysLeft(iso: string, now: number = Date.now()): number {
  return Math.max(0, Math.floor((new Date(iso).getTime() - now) / 86_400_000));
}
