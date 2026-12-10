// The signed-in person (GET /me) and what they may do. Pure functions, unit-tested; the reactive
// session lives in session.svelte.ts.

export type Role = 'maintainer' | 'viewer';

export interface Me {
  id: number;
  email: string;
  name: string;
  admin: boolean;
  /** Project name → role, for projects the person is a member of. */
  roles: Record<string, Role>;
}

/** roleIn is the person's membership role in a project, or null when not a member. */
export function roleIn(me: Me | null, project: string): Role | null {
  return me?.roles[project] ?? null;
}

/** canMaintain: admins and maintainers change a project's settings, members, tokens and rules. */
export function canMaintain(me: Me | null, project: string): boolean {
  return me !== null && (me.admin || roleIn(me, project) === 'maintainer');
}

/**
 * signInURL starts the website sign-in and comes back to the current page. The server accepts
 * same-origin paths only, so the hash route travels as part of the path.
 */
export function signInURL(hash: string): string {
  const back = '/' + (hash.startsWith('#') ? hash : '');
  return `/auth/login?return_to=${encodeURIComponent(back)}`;
}

/** initials for the account button ("Ada Lovelace" → "AL", falling back to the email). */
export function initials(me: Me): string {
  const words = (me.name.trim() || me.email).split(/[^\p{L}\p{N}]+/u).filter((w) => w !== '');
  return words
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? '')
    .join('');
}
