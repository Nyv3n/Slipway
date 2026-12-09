// Release policy types and wording (FR-094; pure, unit-tested).

export type Trigger = 'every_commit' | 'version_change' | 'manual';
export type Versioning = 'auto' | 'build_file';

export interface ReleasePolicy {
  trigger: Trigger;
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

export const TRIGGERS: { value: Trigger; label: string }[] = [
  { value: 'every_commit', label: 'Automatically after every commit users notice' },
  { value: 'version_change', label: 'Automatically when the build file version changes' },
  { value: 'manual', label: 'Only when asked' },
];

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
export function policySummary(p: ReleasePolicy): string {
  const when = TRIGGERS.find((t) => t.value === p.trigger)?.label ?? p.trigger;
  const version = VERSIONINGS.find((v) => v.value === p.versioning)?.label.toLowerCase() ?? p.versioning;
  const review = p.review ? 'changelog waits for approval' : 'changelog published directly';
  return `${when} · ${p.channel} · ${review} · version: ${version}`;
}

/** policyBody is the PUT body. */
export function policyBody(p: ReleasePolicy): Omit<ReleasePolicy, 'updated_at' | 'updated_by'> {
  return { trigger: p.trigger, channel: p.channel, review: p.review, versioning: p.versioning };
}
