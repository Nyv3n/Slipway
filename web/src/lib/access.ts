// Members, deploy tokens and accounts (FR-105, FR-108): API shapes and pure helpers (unit-tested).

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

export interface Account {
  id: number;
  email: string;
  name: string;
  admin: boolean;
  disabled: boolean;
  created_at: string;
  last_login_at?: string;
}

export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  action: string;
  target: string;
  details: Record<string, unknown>;
}

const enc = encodeURIComponent;

export const membersPath = (project: string) => `/projects/${enc(project)}/members`;
export const memberPath = (project: string, id: number) => `${membersPath(project)}/${id}`;
export const deployTokensPath = (project: string) => `/projects/${enc(project)}/deploy-tokens`;
export const deployTokenPath = (project: string, id: number) => `${deployTokensPath(project)}/${id}`;
export const projectAuditPath = (project: string, cursor: string | null = null, limit = 20) =>
  `/projects/${enc(project)}/audit?limit=${limit}` + (cursor ? `&cursor=${enc(cursor)}` : '');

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
