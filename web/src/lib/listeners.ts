// Listener API types, form mapping and display helpers (pure; unit-tested).

export const EVENT_TYPES = [
  'version.published',
  'version.yanked',
  'version.unyanked',
  'version.trashed',
  'version.restored',
  'version.deleted',
  'project.trashed',
  'project.restored',
  'project.deleted',
] as const;

export const CHANNELS = ['release', 'rc', 'beta', 'alpha'] as const;

/** Event types with a notice template (every type but version.published, plus the test message). */
export const NOTICE_TYPES = [...EVENT_TYPES.slice(1), 'publisher.test'] as const;

/** Placeholders Discord templates may use (FR-092). */
export const RELEASE_PLACEHOLDERS = [
  'project',
  'project_name',
  'version',
  'channel',
  'summary',
  'url',
  'file',
  'file_size',
  'sha256',
  'published_by',
  'commit',
  'commit_short',
  'date',
] as const;
export const NOTICE_PLACEHOLDERS = ['project', 'project_name', 'version', 'event', 'date'] as const;

/** A Discord listener's message format as the API stores it; empty fields keep the built-in message. */
export interface DiscordFormat {
  username?: string;
  avatar_url?: string;
  mention?: string;
  published: {
    content?: string;
    title?: string;
    description?: string;
    footer?: string;
    color?: string;
    hide_embed?: boolean;
    hide_changelog?: boolean;
    hide_file?: boolean;
  };
  notices?: Record<string, string>;
}

/** The editable form of a DiscordFormat. color '' = channel color. */
export interface FormatForm {
  username: string;
  avatarURL: string;
  mention: string;
  content: string;
  title: string;
  description: string;
  footer: string;
  color: string;
  hideEmbed: boolean;
  hideChangelog: boolean;
  hideFile: boolean;
  notices: Record<string, string>;
}

export function emptyFormat(): FormatForm {
  return {
    username: '',
    avatarURL: '',
    mention: '',
    content: '',
    title: '',
    description: '',
    footer: '',
    color: '',
    hideEmbed: false,
    hideChangelog: false,
    hideFile: false,
    notices: {},
  };
}

export function formatFormOf(d?: DiscordFormat | null): FormatForm {
  const f = emptyFormat();
  if (!d) return f;
  const p = d.published ?? {};
  return {
    username: d.username ?? '',
    avatarURL: d.avatar_url ?? '',
    mention: d.mention ?? '',
    content: p.content ?? '',
    title: p.title ?? '',
    description: p.description ?? '',
    footer: p.footer ?? '',
    color: p.color ?? '',
    hideEmbed: p.hide_embed ?? false,
    hideChangelog: p.hide_changelog ?? false,
    hideFile: p.hide_file ?? false,
    notices: { ...(d.notices ?? {}) },
  };
}

/** formatBody converts the form for the API; null when it changes nothing (built-in messages). */
export function formatBody(f: FormatForm): DiscordFormat | null {
  const t = (s: string) => s.trim();
  const notices = Object.fromEntries(Object.entries(f.notices).filter(([, v]) => t(v) !== '').map(([k, v]) => [k, t(v)]));
  const d: DiscordFormat = { published: {} };
  if (t(f.username)) d.username = t(f.username);
  if (t(f.avatarURL)) d.avatar_url = t(f.avatarURL);
  if (t(f.mention)) d.mention = t(f.mention);
  for (const [key, value] of [
    ['content', f.content],
    ['title', f.title],
    ['description', f.description],
    ['footer', f.footer],
    ['color', f.color],
  ] as const) {
    if (t(value)) d.published[key] = t(value);
  }
  if (f.hideEmbed) d.published.hide_embed = true;
  if (f.hideChangelog) d.published.hide_changelog = true;
  if (f.hideFile) d.published.hide_file = true;
  if (Object.keys(notices).length > 0) d.notices = notices;
  const changed = d.username || d.avatar_url || d.mention || Object.keys(d.published).length > 0 || d.notices;
  return changed ? d : null;
}

export interface PreviewMessage {
  content: string;
  username?: string;
  avatar_url?: string;
  embed?: { title?: string; description?: string; url?: string; color: number; footer?: string };
  attachment?: { name: string; size: number };
}

export interface PreviewView {
  sample: 'latest' | 'example';
  messages: PreviewMessage[];
}

/** colorHex turns a Discord color number into #rrggbb. */
export function colorHex(n: number): string {
  return `#${n.toString(16).padStart(6, '0')}`;
}

export type Kind = 'discord' | 'webhook';

export interface ListenerFilter {
  types: string[];
  projects: string[];
  channels: string[];
}

export interface ListenerView {
  id: number;
  name: string;
  kind: Kind;
  scope: string;
  enabled: boolean;
  /** Global listeners: also events of private projects (FR-105). */
  include_private: boolean;
  filter: ListenerFilter;
  settings: {
    url: string; // masked
    secret_set: boolean;
    secret_hint?: string;
    attachment_limit: number;
    public_base_url: string;
    discord?: DiscordFormat;
  };
  cursor: number;
  created_at: string;
  updated_at: string;
  /** Full signing secret: only in the response that created or rotated it. */
  secret?: string;
}

export interface AttemptView {
  at: string;
  duration_ms: number;
  outcome: 'ok' | 'http_error' | 'network_error' | 'timeout' | 'rejected';
  http_status?: number;
  summary: string;
}

export interface DeliveryView {
  id: number;
  listener_id: number;
  event: { position: number; id: string; type: string; project: string; version?: string; occurred_at: string };
  status: 'pending' | 'in_flight' | 'succeeded' | 'failed';
  attempts: number;
  next_attempt_at?: string;
  confirmed_at?: string;
  progress?: string;
  last_error?: string;
  recent_attempts: AttemptView[];
}

/** Signing choice: on create "generate" | "none"; on edit "keep" | "rotate" | "none". */
export type SecretMode = 'generate' | 'keep' | 'rotate' | 'none';

export interface ListenerForm {
  name: string;
  kind: Kind;
  project: string; // '' = all projects (global scope)
  includePrivate: boolean; // global scope only
  enabled: boolean;
  url: string; // '' on edit keeps the stored URL
  secretMode: SecretMode;
  types: string[];
  channels: string[];
  projects: string[];
  attachmentMiB: number;
  publicBaseURL: string;
  format: FormatForm;
}

const MiB = 1024 * 1024;

export function emptyForm(kind: Kind = 'discord'): ListenerForm {
  return {
    name: '',
    kind,
    project: '',
    includePrivate: false,
    enabled: true,
    url: '',
    secretMode: 'generate',
    types: [],
    channels: [],
    projects: [],
    attachmentMiB: 10,
    publicBaseURL: '',
    format: emptyFormat(),
  };
}

export function formOf(l: ListenerView): ListenerForm {
  return {
    name: l.name,
    kind: l.kind,
    project: l.scope.startsWith('project:') ? l.scope.slice('project:'.length) : '',
    includePrivate: l.include_private,
    enabled: l.enabled,
    url: '',
    secretMode: l.settings.secret_set ? 'keep' : 'none',
    types: [...l.filter.types],
    channels: [...l.filter.channels],
    projects: [...l.filter.projects],
    attachmentMiB: Math.round((l.settings.attachment_limit / MiB) * 100) / 100,
    publicBaseURL: l.settings.public_base_url,
    format: formatFormOf(l.settings.discord),
  };
}

/** toBody builds the POST /listeners or PUT /listeners/{id} body from the form. */
export function toBody(f: ListenerForm, creating: boolean): Record<string, unknown> {
  const settings: Record<string, unknown> = {};
  if (creating || f.url.trim() !== '') settings.url = f.url.trim();
  if (f.kind === 'webhook') {
    if (f.secretMode === 'none') settings.secret = '';
    if (f.secretMode === 'rotate' && !creating) settings.rotate_secret = true;
  } else {
    settings.attachment_limit = Math.round(f.attachmentMiB * MiB);
    settings.public_base_url = f.publicBaseURL.trim();
    settings.discord = formatBody(f.format);
  }
  const body: Record<string, unknown> = {
    name: f.name.trim(),
    scope: f.project === '' ? 'global' : `project:${f.project}`,
    include_private: f.project === '' && f.includePrivate,
    enabled: f.enabled,
    filter: { types: f.types, channels: f.channels, projects: f.project === '' ? f.projects : [] },
    settings,
  };
  if (creating) body.kind = f.kind;
  return body;
}

/** filterSummary describes which events a listener receives. */
export function filterSummary(l: Pick<ListenerView, 'kind' | 'scope' | 'filter'>): string {
  const types =
    l.filter.types.length > 0
      ? l.filter.types.join(', ')
      : l.kind === 'discord'
        ? 'version.published'
        : 'all events';
  const parts = [types];
  if (l.scope.startsWith('project:')) parts.push(`project ${l.scope.slice(8)}`);
  else if (l.filter.projects.length > 0) parts.push(`projects ${l.filter.projects.join(', ')}`);
  if (l.filter.channels.length > 0) parts.push(`channels ${l.filter.channels.join(', ')}`);
  return parts.join(' · ');
}

export function listenerPath(id: number): string {
  return `/listeners/${id}`;
}

export function deliveriesPath(id: number, cursor?: string | null): string {
  const base = `/listeners/${id}/deliveries`;
  return cursor ? `${base}?cursor=${encodeURIComponent(cursor)}` : base;
}

export function retryPath(deliveryID: number): string {
  return `/deliveries/${deliveryID}/retry`;
}

/** canRetry: failed deliveries and waiting retries can be re-triggered; in-flight and done cannot. */
export function canRetry(d: Pick<DeliveryView, 'status'>): boolean {
  return d.status === 'failed' || d.status === 'pending';
}

export function attemptLabel(a: AttemptView): string {
  const status = a.http_status ? ` ${a.http_status}` : '';
  return `${a.outcome.replace('_', ' ')}${status} · ${a.duration_ms} ms`;
}

export function toggle(list: string[], value: string): string[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
}

/** previewBody builds the POST /listeners/preview body for a Discord listener form. */
export function previewBody(f: ListenerForm, eventType: string): Record<string, unknown> {
  return {
    scope: f.project === '' ? 'global' : `project:${f.project}`,
    event_type: eventType,
    settings: {
      attachment_limit: Math.round(f.attachmentMiB * MiB),
      public_base_url: f.publicBaseURL.trim(),
      discord: formatBody(f.format),
    },
  };
}
