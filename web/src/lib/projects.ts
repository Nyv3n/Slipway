// The project list: view state in the address, listing paths and pins (pure; unit-tested).
import type { Project } from './browse';

export type ProjectSort = 'released' | 'name' | 'created';
export type ProjectVisibility = '' | 'internal' | 'private';

/** ProjectView is what the person chose: search text, filters and order. */
export interface ProjectView {
  q: string;
  visibility: ProjectVisibility;
  mine: boolean;
  prerelease: boolean;
  sort: ProjectSort;
}

/** ListedProject is a project of the list: the project plus its sort key and the person's pin. */
export interface ListedProject extends Project {
  released_at?: string | null;
  pinned?: boolean;
}

export interface ProjectPage {
  items: ListedProject[];
  next_cursor: string | null;
}

export const defaultView: ProjectView = { q: '', visibility: '', mine: false, prerelease: false, sort: 'released' };

export const sortLabels: Record<ProjectSort, string> = {
  released: 'Recently released',
  name: 'Name',
  created: 'Recently created',
};

/** viewFromQuery reads the view from the address query; unknown values fall back to the defaults. */
export function viewFromQuery(query: URLSearchParams): ProjectView {
  const vis = query.get('visibility');
  const sort = query.get('sort');
  return {
    q: query.get('q') ?? '',
    visibility: vis === 'internal' || vis === 'private' ? vis : '',
    mine: query.get('mine') === '1',
    prerelease: query.get('prerelease') === '1',
    sort: sort === 'name' || sort === 'created' ? sort : 'released',
  };
}

/** viewQuery is the address query of a view; defaults are left out so the plain list has a plain address. */
export function viewQuery(v: ProjectView): Record<string, string> {
  return {
    q: v.q.trim(),
    visibility: v.visibility,
    mine: v.mine ? '1' : '',
    prerelease: v.prerelease ? '1' : '',
    sort: v.sort === 'released' ? '' : v.sort,
  };
}

/** listPath is the API path of one listing request for a view. */
export function listPath(
  v: ProjectView,
  opts: { pinned?: 'only' | 'exclude'; cursor?: string; limit?: number } = {},
): string {
  const p = new URLSearchParams();
  const q = v.q.trim();
  if (q) p.set('q', q);
  if (v.visibility) p.set('visibility', v.visibility);
  if (v.mine) p.set('mine', 'true');
  if (v.prerelease) p.set('prerelease', 'true');
  if (v.sort !== 'released') p.set('sort', v.sort);
  if (opts.pinned) p.set('pinned', opts.pinned);
  if (opts.limit) p.set('limit', String(opts.limit));
  if (opts.cursor) p.set('cursor', opts.cursor);
  const s = p.toString();
  return '/projects' + (s ? `?${s}` : '');
}

/** pinPath is the API path that pins (PUT) or unpins (DELETE) a project for the signed-in person. */
export function pinPath(project: string): string {
  return `/projects/${encodeURIComponent(project)}/pin`;
}

/** activeFilters names the filters of a view for the "nothing matches" message (the search text apart). */
export function activeFilters(v: ProjectView): string[] {
  const out: string[] = [];
  if (v.visibility) out.push(v.visibility === 'private' ? 'Private' : 'Internal');
  if (v.mine) out.push('My projects');
  if (v.prerelease) out.push('Has a pre-release');
  return out;
}

/** isFiltered reports whether a view narrows the list (search or a filter; the order does not). */
export function isFiltered(v: ProjectView): boolean {
  return v.q.trim() !== '' || activeFilters(v).length > 0;
}

/** appendNew adds the projects of a next page that are not shown yet, so each appears once. */
export function appendNew(shown: ListedProject[], next: ListedProject[]): ListedProject[] {
  const seen = new Set(shown.map((p) => p.name));
  return [...shown, ...next.filter((p) => !seen.has(p.name))];
}

/**
 * allProjects reads every project of a view (by default all the caller may read, by name), following the
 * pages: for pickers that offer all projects (guide, listeners, settings, device approval).
 */
export async function allProjects(
  get: <T>(path: string) => Promise<T>,
  view: ProjectView = { ...defaultView, sort: 'name' },
): Promise<ListedProject[]> {
  const out: ListedProject[] = [];
  let cursor = '';
  for (;;) {
    const page = await get<ProjectPage>(listPath(view, { limit: 100, cursor }));
    out.push(...page.items);
    if (!page.next_cursor) return out;
    cursor = page.next_cursor;
  }
}

/** comesBefore reports whether project a comes before b in the order sort (as the server orders). */
function comesBefore(a: ListedProject, b: ListedProject, sort: ProjectSort): boolean {
  if (sort === 'name') return a.name < b.name;
  if (sort === 'released') {
    const ra = a.released_at ?? '';
    const rb = b.released_at ?? '';
    if (ra !== rb) return ra === '' ? false : rb === '' ? true : ra > rb;
  }
  if (a.created_at !== b.created_at) return a.created_at > b.created_at;
  return a.name < b.name;
}

/**
 * placeUnpinned puts a project that was just unpinned back into the shown list where the order puts
 * it; when it belongs after everything shown and more pages exist, it is left to a later page.
 */
export function placeUnpinned(
  shown: ListedProject[],
  p: ListedProject,
  sort: ProjectSort,
  more: boolean,
): ListedProject[] {
  const rest = shown.filter((x) => x.name !== p.name);
  const at = rest.findIndex((x) => comesBefore(p, x, sort));
  if (at >= 0) return [...rest.slice(0, at), p, ...rest.slice(at)];
  return more ? rest : [...rest, p];
}
