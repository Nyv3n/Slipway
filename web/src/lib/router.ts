// Hash-based routing: the server always serves index.html, routes live after '#'.

export type RouteDef = { name: string; pattern: string };
export type Route = { name: string; params: Record<string, string> };

const NOT_FOUND: Route = { name: 'not-found', params: {} };

function segments(path: string): string[] {
  return path.split('/').filter((s) => s !== '');
}

/** matchRoute resolves a location hash such as "#/projects/x" against the route definitions. */
export function matchRoute(defs: readonly RouteDef[], hash: string): Route {
  const raw = hash.replace(/^#/, '').split('?')[0] ?? '';
  let parts: string[];
  try {
    parts = segments(raw).map((s) => decodeURIComponent(s));
  } catch {
    return NOT_FOUND;
  }
  for (const def of defs) {
    const pattern = segments(def.pattern);
    if (pattern.length !== parts.length) continue;
    const params: Record<string, string> = {};
    let ok = true;
    for (let i = 0; i < pattern.length; i++) {
      const p = pattern[i] as string;
      const v = parts[i] as string;
      if (p.startsWith(':')) params[p.slice(1)] = v;
      else if (p !== v) {
        ok = false;
        break;
      }
    }
    if (ok) return { name: def.name, params };
  }
  return NOT_FOUND;
}

/** href builds a link to a route from raw (unencoded) path segments. */
export function href(...parts: string[]): string {
  return '#/' + parts.map((p) => encodeURIComponent(p)).join('/');
}

/** routeQuery reads the query after '?' of a hash route ("#/projects/x?tab=members"). */
export function routeQuery(hash: string): URLSearchParams {
  const i = hash.indexOf('?');
  return new URLSearchParams(i < 0 ? '' : hash.slice(i + 1));
}

/** hrefQuery builds a link to a route with query parameters; empty values are left out. */
export function hrefQuery(parts: string[], query: Record<string, string>): string {
  const q = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== ''));
  const s = q.toString();
  return href(...parts) + (s ? `?${s}` : '');
}

const TITLES: Record<string, string> = {
  projects: 'Projects',
  guide: 'Changelog guide',
  listeners: 'Listeners',
  settings: 'Settings',
  trash: 'Trash',
  audit: 'Audit log',
  users: 'Users',
  account: 'Account',
  authorize: 'Connect an agent',
  'not-found': 'Page not found',
};

/** routeLabel names a route for the header on phones and the document title. */
export function routeLabel(route: Route): string {
  if (route.name === 'project') return route.params.project ?? '';
  if (route.name === 'version') return `${route.params.project ?? ''} ${route.params.version ?? ''}`;
  return TITLES[route.name] ?? '';
}

/** pageTitle is the document title of a route ("my-plugin 1.2.0 · PublisherMCP"). */
export function pageTitle(route: Route, app = 'PublisherMCP'): string {
  const label = routeLabel(route);
  return label ? `${label} · ${app}` : app;
}
