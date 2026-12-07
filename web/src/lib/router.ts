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
