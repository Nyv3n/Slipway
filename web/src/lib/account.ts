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

/** MeResponse is GET /me: the kit's account and CSRF token plus Slipway's roles. */
export interface MeResponse {
  account: { id: number; email: string; name: string; admin: boolean };
  csrf_token: string;
  roles?: Record<string, Role>;
}

/** meFrom flattens GET /me into the signed-in person. */
export function meFrom(r: MeResponse): Me {
  return { ...r.account, roles: r.roles ?? {} };
}

/** roleIn is the person's membership role in a project, or null when not a member. */
export function roleIn(me: Me | null, project: string): Role | null {
  return me?.roles[project] ?? null;
}

/** canMaintain: admins and maintainers change a project's settings, members, tokens and rules. */
export function canMaintain(me: Me | null, project: string): boolean {
  return me !== null && (me.admin || roleIn(me, project) === 'maintainer');
}
