// Browse API types, paths and display helpers (pure; unit-tested).

export type Channel = 'alpha' | 'beta' | 'rc' | 'release';
export const CHANNELS: readonly Channel[] = ['release', 'rc', 'beta', 'alpha'];

export interface VersionRef {
  version: string;
  published_at: string;
}

export interface Project {
  name: string;
  display_name: string;
  description: string;
  /** internal: every signed-in person reads it; private: members and admins only (FR-105). */
  visibility: 'internal' | 'private';
  state: string;
  created_at: string;
  updated_at: string;
  latest_release?: VersionRef;
  latest_prerelease?: Partial<Record<Exclude<Channel, 'release'>, VersionRef>>;
}

export interface FileInfo {
  name: string;
  role: 'primary' | 'sources' | 'javadoc' | 'other';
  size: number;
  sha256: string;
  content_type: string;
  download_path: string;
}

export interface Version {
  project: string;
  version: string;
  channel: Channel;
  state: string;
  published_at: string;
  published_by: string;
  summary?: string;
  changelog_markdown?: string;
  changelog_text?: string;
  changelog_html?: string;
  files?: FileInfo[];
  /** The commit the files were built from, when the publish recorded one. */
  source?: { commit: string; dirty: boolean };
  api_path: string;
  web_path: string;
}

export interface VersionFilter {
  channels: Channel[]; // empty = all
  includeYanked: boolean;
}

const seg = encodeURIComponent;

export function projectPath(project: string): string {
  return `/projects/${seg(project)}`;
}

export function versionPath(project: string, version: string): string {
  return `${projectPath(project)}/versions/${seg(version)}`;
}

/** versionsPath builds the keyset-paginated version list query. */
export function versionsPath(project: string, f: VersionFilter, cursor: string | null, limit = 50): string {
  const q = new URLSearchParams({ limit: String(limit) });
  if (f.channels.length > 0 && f.channels.length < CHANNELS.length) q.set('channel', [...f.channels].sort().join(','));
  if (f.includeYanked) q.set('include', 'yanked');
  if (cursor) q.set('cursor', cursor);
  return `${projectPath(project)}/versions?${q.toString()}`;
}

/** numbers returns the numeric part of a version ("1.4.0-beta.2+x" → [1, 4, 0]). */
function numbers(version: string): number[] {
  return (version.split(/[-+]/)[0] ?? '').split('.').map(Number);
}

/**
 * isNewerLine reports whether pre-release `pre` is newer than final release `release`. A pre-release
 * always sorts below the final release of the same number, so only the numbers decide.
 */
export function isNewerLine(pre: string, release: string): boolean {
  const a = numbers(pre);
  const b = numbers(release);
  for (let i = 0; i < 3; i++) {
    const d = (a[i] ?? 0) - (b[i] ?? 0);
    if (d !== 0) return d > 0;
  }
  return false;
}

/**
 * prereleases lists, per channel (rc, beta, alpha), the latest pre-release that is newer than the
 * latest final release (spec US4 scenario 1); all of them when there is no release yet.
 */
export function prereleases(p: Project): { channel: Channel; ref: VersionRef }[] {
  const out: { channel: Channel; ref: VersionRef }[] = [];
  const release = p.latest_release?.version;
  for (const ch of ['rc', 'beta', 'alpha'] as const) {
    const ref = p.latest_prerelease?.[ch];
    if (ref && (!release || isNewerLine(ref.version, release))) out.push({ channel: ch, ref });
  }
  return out;
}

/** formatBytes renders a size with binary units, e.g. 1536 → "1.5 KiB". */
export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ['KiB', 'MiB', 'GiB', 'TiB'];
  let v = n;
  let i = -1;
  do {
    v /= 1024;
    i++;
  } while (v >= 1024 && i < units.length - 1);
  return `${v >= 100 ? Math.round(v) : v.toFixed(1).replace(/\.0$/, '')} ${units[i]}`;
}

/** shortHash shows the first and last characters of a hex digest. */
export function shortHash(hex: string): string {
  return hex.length <= 16 ? hex : `${hex.slice(0, 8)}…${hex.slice(-8)}`;
}

/** absoluteURL resolves an API path against the page origin for copying. */
export function absoluteURL(path: string, origin: string): string {
  return new URL(path, origin).toString();
}

/** DownloadLink is a single-use, 60-second link the service issues for the clipboard helper. */
export interface DownloadLink {
  url: string;
  token: string;
  expires_at: string;
  file: string;
  sha256: string;
}

/** downloadLinkPath is where to ask for a download link to a file (FR-065). */
export function downloadLinkPath(f: FileInfo): string {
  return `${f.download_path}/download-link`;
}

/**
 * helperLink builds the clipboard helper link from an issued download link
 * (contracts/clipboard-helper.md). The helper fetches only from its configured service.
 */
export function helperLink(l: DownloadLink): string {
  const q = new URLSearchParams({ token: l.token, file: l.file, sha256: l.sha256 });
  return `publishermcp://copy?${q.toString()}`;
}

/** relativeTime renders an ISO date relative to now ("3 days ago"), rounding down. */
export function relativeTime(iso: string, now: number = Date.now()): string {
  const seconds = (now - new Date(iso).getTime()) / 1000;
  if (Number.isNaN(seconds)) return '';
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ['year', 86400 * 365],
    ['month', 86400 * 30],
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ];
  const rtf = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) return rtf.format(-Math.trunc(seconds / size), unit);
  }
  return rtf.format(-Math.trunc(seconds), 'second');
}

export const roleOrder: Record<FileInfo['role'], number> = { primary: 0, sources: 1, javadoc: 2, other: 3 };

/** sortFiles puts the primary file first, then sources, javadoc and others, each by name. */
export function sortFiles(files: readonly FileInfo[]): FileInfo[] {
  return [...files].sort((a, b) => roleOrder[a.role] - roleOrder[b.role] || a.name.localeCompare(b.name));
}

const COVER_ANGLES = [105, 135, 165, 195] as const;

/**
 * coverAngle picks the gradient angle of a project's card cover from its name, so a project always
 * has the same cover and neighbouring cards differ (design-guide.md section 3.4).
 */
export function coverAngle(name: string): number {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return COVER_ANGLES[h % COVER_ANGLES.length] as number;
}

/** projectInitials are the two letters on a card cover ("Homes Plus" → "HP", "homes" → "HO"). */
export function projectInitials(displayName: string): string {
  const words = displayName.split(/[^\p{L}\p{N}]+/u).filter((w) => w !== '');
  const first = words[0] ?? '';
  const second = words[1];
  const letters = second ? [...first][0]! + [...second][0]! : [...first].slice(0, 2).join('');
  return letters.toUpperCase() || '?';
}

export interface TextPart {
  text: string;
  match: boolean;
}

/** highlightParts splits text around case-insensitive matches of the query, for <mark>. */
export function highlightParts(text: string, query: string): TextPart[] {
  const q = query.trim().toLowerCase();
  if (q === '') return text === '' ? [] : [{ text, match: false }];
  const lower = text.toLowerCase();
  const parts: TextPart[] = [];
  let from = 0;
  for (let i = lower.indexOf(q); i >= 0; i = lower.indexOf(q, from)) {
    if (i > from) parts.push({ text: text.slice(from, i), match: false });
    parts.push({ text: text.slice(i, i + q.length), match: true });
    from = i + q.length;
  }
  if (from < text.length) parts.push({ text: text.slice(from), match: false });
  return parts;
}

/**
 * actorLabel shows who did something in a friendlier form than the stored actor id:
 * "user:a@x" → "a@x", "agent:Claude Code (user:a@x)" → "Claude Code for a@x",
 * "deploy:homes/server" → "deploy token server". Other actors are shown as they are.
 */
export function actorLabel(actor: string): string {
  const agent = /^agent:(.*) \(user:(.*)\)$/.exec(actor);
  if (agent) return `${agent[1]} for ${agent[2]}`;
  if (actor.startsWith('user:')) return actor.slice(5);
  const deploy = /^deploy:[^/]*\/(.*)$/.exec(actor);
  if (deploy) return `deploy token ${deploy[1]}`;
  return actor;
}
