// Release policy and trigger catalog types and wording (FR-094, FR-098; pure, unit-tested).

export type Versioning = 'auto' | 'build_file';

export interface ReleasePolicy {
  /** A trigger name from the catalog. */
  trigger: string;
  channel: 'alpha' | 'beta' | 'rc' | 'release';
  review: boolean;
  versioning: Versioning;
  updated_at?: string;
  updated_by?: string;
}

export interface ReleasePolicyView {
  configured: boolean;
  policy?: ReleasePolicy;
}

/** An entry of the shared release trigger catalog. */
export interface TriggerView {
  name: string;
  description: string;
  builtin: boolean;
  created_by: string;
  created_at: string | null;
  updated_by: string;
  updated_at: string | null;
  used_by: string[];
}

export const TRIGGERS_PATH = '/release-triggers';

export function triggerPath(name: string): string {
  return `${TRIGGERS_PATH}/${encodeURIComponent(name)}`;
}

/** triggerLabel describes a trigger by its catalog description (without the final period). */
export function triggerLabel(name: string, catalog: readonly TriggerView[]): string {
  const d = catalog.find((t) => t.name === name)?.description;
  return d ? d.replace(/\.$/, '') : name;
}

export const VERSIONINGS: { value: Versioning; label: string }[] = [
  { value: 'auto', label: 'Next version after the latest published one' },
  { value: 'build_file', label: 'The version in the build file' },
];

export function releasePolicyPath(project: string): string {
  return `/projects/${encodeURIComponent(project)}/release-policy`;
}

export function defaultPolicy(): ReleasePolicy {
  return { trigger: 'every_commit', channel: 'beta', review: false, versioning: 'auto' };
}

/** policySummary describes a policy in one line. */
export function policySummary(p: ReleasePolicy, catalog: readonly TriggerView[]): string {
  const when = triggerLabel(p.trigger, catalog);
  const version = VERSIONINGS.find((v) => v.value === p.versioning)?.label.toLowerCase() ?? p.versioning;
  const review = p.review ? 'changelog waits for approval' : 'changelog published directly';
  return `${when} · ${p.channel} · ${review} · version: ${version}`;
}

/** policyBody is the PUT body. */
export function policyBody(p: ReleasePolicy): Omit<ReleasePolicy, 'updated_at' | 'updated_by'> {
  return { trigger: p.trigger, channel: p.channel, review: p.review, versioning: p.versioning };
}
