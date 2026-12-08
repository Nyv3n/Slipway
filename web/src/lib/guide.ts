// Changelog guide API types, paths and diff parsing (pure; unit-tested).

export type Scope = 'global' | `project:${string}`;

export interface GuideView {
  project?: string;
  text: string;
  global_rev: number;
  project_rev?: number;
  global_rules: string;
  project_rules?: string;
}

export interface GuideRevision {
  scope: Scope;
  rev: number;
  author: string;
  note?: string;
  base_rev: number;
  created_at: string;
  text?: string;
  diff_from?: number;
  diff?: string;
  api_path: string;
}

export interface Page<T> {
  items: T[];
  next_cursor: string | null;
}

export function scopeOf(project: string): Scope {
  return project === '' ? 'global' : `project:${project}`;
}

export function guidePath(project: string): string {
  return project === '' ? '/guide' : `/guide?project=${encodeURIComponent(project)}`;
}

export function revisionsPath(scope: Scope, cursor?: string | null): string {
  const base = `/guide/${encodeURIComponent(scope)}/revisions`;
  return cursor ? `${base}?cursor=${encodeURIComponent(cursor)}` : base;
}

/** revisionPath includes a diff from the previous revision (rev 1 diffs from the empty guide). */
export function revisionPath(scope: Scope, rev: number): string {
  return `/guide/${encodeURIComponent(scope)}/revisions/${rev}?diff_from=${rev - 1}`;
}

export function updatePath(scope: Scope): string {
  return `/guide/${encodeURIComponent(scope)}`;
}

export type DiffKind = 'file' | 'hunk' | 'add' | 'del' | 'ctx';
export interface DiffLine {
  kind: DiffKind;
  text: string;
}

/** parseUnifiedDiff classifies the lines of a unified diff for display. */
export function parseUnifiedDiff(diff: string): DiffLine[] {
  if (diff === '') return [];
  const lines = diff.endsWith('\n') ? diff.slice(0, -1).split('\n') : diff.split('\n');
  return lines.map((text, i): DiffLine => {
    if (i < 2 && (text.startsWith('--- ') || text.startsWith('+++ '))) return { kind: 'file', text };
    if (text.startsWith('@@')) return { kind: 'hunk', text };
    if (text.startsWith('+')) return { kind: 'add', text };
    if (text.startsWith('-')) return { kind: 'del', text };
    return { kind: 'ctx', text };
  });
}
