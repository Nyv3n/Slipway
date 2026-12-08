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
  filter: ListenerFilter;
  settings: {
    url: string; // masked
    secret_set: boolean;
    secret_hint?: string;
    attachment_limit: number;
    public_base_url: string;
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
  enabled: boolean;
  url: string; // '' on edit keeps the stored URL
  secretMode: SecretMode;
  types: string[];
  channels: string[];
  projects: string[];
  attachmentMiB: number;
  publicBaseURL: string;
}

const MiB = 1024 * 1024;

export function emptyForm(kind: Kind = 'discord'): ListenerForm {
  return {
    name: '',
    kind,
    project: '',
    enabled: true,
    url: '',
    secretMode: 'generate',
    types: [],
    channels: [],
    projects: [],
    attachmentMiB: 10,
    publicBaseURL: '',
  };
}

export function formOf(l: ListenerView): ListenerForm {
  return {
    name: l.name,
    kind: l.kind,
    project: l.scope.startsWith('project:') ? l.scope.slice('project:'.length) : '',
    enabled: l.enabled,
    url: '',
    secretMode: l.settings.secret_set ? 'keep' : 'none',
    types: [...l.filter.types],
    channels: [...l.filter.channels],
    projects: [...l.filter.projects],
    attachmentMiB: Math.round((l.settings.attachment_limit / MiB) * 100) / 100,
    publicBaseURL: l.settings.public_base_url,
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
  }
  const body: Record<string, unknown> = {
    name: f.name.trim(),
    scope: f.project === '' ? 'global' : `project:${f.project}`,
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
