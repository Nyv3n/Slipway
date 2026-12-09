// Admin API types and helpers for settings, trash and audit screens (pure; unit-tested).
import { formatBytes } from './browse';

export type SettingKey =
  | 'max_file_size'
  | 'keep_last.alpha'
  | 'keep_last.beta'
  | 'keep_last.rc'
  | 'keep_last.release'
  | 'auto_prune'
  | 'trash_days';

export interface SettingsView {
  scope: string;
  values: Partial<Record<SettingKey, string>>;
  inherited: Record<SettingKey, string>;
  effective: Record<SettingKey, string>;
}

export interface SettingField {
  key: SettingKey;
  label: string;
  kind: 'mib' | 'count' | 'bool' | 'days';
  help: string;
}

export const SETTING_FIELDS: SettingField[] = [
  { key: 'max_file_size', label: 'Max file size (MiB)', kind: 'mib', help: 'Largest single file a publish may upload.' },
  { key: 'auto_prune', label: 'Auto-prune', kind: 'bool', help: 'Move the oldest versions of a channel to the trash when it exceeds its keep-last limit.' },
  { key: 'keep_last.release', label: 'Keep last releases', kind: 'count', help: '0 keeps all.' },
  { key: 'keep_last.rc', label: 'Keep last rc', kind: 'count', help: '0 keeps all.' },
  { key: 'keep_last.beta', label: 'Keep last beta', kind: 'count', help: '0 keeps all.' },
  { key: 'keep_last.alpha', label: 'Keep last alpha', kind: 'count', help: '0 keeps all.' },
  { key: 'trash_days', label: 'Trash period (days)', kind: 'days', help: 'How long trashed items stay restorable.' },
];

const MiB = 1024 * 1024;

/** SettingsForm holds one input value per key; '' means "not set here: inherit". */
export type SettingsForm = Record<SettingKey, string>;

export function formOf(view: SettingsView): SettingsForm {
  const form = {} as SettingsForm;
  for (const f of SETTING_FIELDS) {
    const raw = view.values[f.key];
    form[f.key] = raw === undefined ? '' : f.kind === 'mib' ? String(Math.round((Number(raw) / MiB) * 100) / 100) : raw;
  }
  return form;
}

/** bodyOf builds the PUT body: only keys set in the form; MiB converted to bytes. */
export function bodyOf(form: SettingsForm): { values: Record<string, string> } {
  const values: Record<string, string> = {};
  for (const f of SETTING_FIELDS) {
    const v = String(form[f.key] ?? '').trim();
    if (v === '') continue;
    values[f.key] = f.kind === 'mib' ? String(Math.round(Number(v) * MiB)) : v;
  }
  return { values };
}

/** displayValue renders a raw setting value for people. */
export function displayValue(key: SettingKey, raw: string | undefined): string {
  if (raw === undefined || raw === '') return '—';
  switch (SETTING_FIELDS.find((f) => f.key === key)?.kind) {
    case 'mib':
      return formatBytes(Number(raw));
    case 'bool':
      return raw === 'true' ? 'on' : 'off';
    case 'count':
      return raw === '0' ? 'keep all' : `keep ${raw}`;
    case 'days':
      return raw === '1' ? '1 day' : `${raw} days`;
  }
  return raw;
}

export interface ProjectRef {
  name: string;
  display_name: string;
  state: string;
  trashed_at?: string;
  purge_at?: string;
}

export interface TrashedVersion {
  project: string;
  version: string;
  prior_state: string;
  trashed_at: string;
  purge_at: string;
}

export interface TrashView {
  projects: ProjectRef[];
  versions: TrashedVersion[];
}

export interface ProjectTokenView {
  project: ProjectRef;
  token: string;
}

export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  action: string;
  target: string;
  details: Record<string, unknown>;
}

/** detailsText renders audit details as "key=value" pairs. */
export function detailsText(details: Record<string, unknown>): string {
  return Object.entries(details)
    .map(([k, v]) => `${k}=${typeof v === 'string' ? v : JSON.stringify(v)}`)
    .join(' · ');
}

/** timeUntil renders a future ISO time relative to now ("in 3 days", "in 5 hours", "due"). */
export function timeUntil(iso: string, now: number = Date.now()): string {
  const ms = new Date(iso).getTime() - now;
  if (ms <= 0) return 'due';
  const hours = Math.floor(ms / 3_600_000);
  if (hours < 1) return 'in less than an hour';
  if (hours < 48) return `in ${hours} hour${hours === 1 ? '' : 's'}`;
  return `in ${Math.floor(hours / 24)} days`;
}

export function versionPath(project: string, version: string): string {
  return `/projects/${encodeURIComponent(project)}/versions/${encodeURIComponent(version)}`;
}

export function projectSettingsPath(project: string): string {
  return project === '' ? '/settings' : `/projects/${encodeURIComponent(project)}/settings`;
}
