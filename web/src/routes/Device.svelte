<script lang="ts">
  import { DeviceApprove, Field, Status, type DeviceFormState } from '@webmcp-kit/ui';
  // Device approval (C23): a script showed a code; the person gives it a deploy token of a project they
  // maintain, with no more access than the script asked for. The kit renders the code, hints and buttons;
  // Slipway renders the fields, with a picker of the person's projects.
  import { canMaintain } from '../lib/account';
  import type { Project } from '../lib/browse';
  import { deviceDefaults } from '../lib/device';
  import type { Page } from '../lib/guide';
  import { api, session } from '../lib/session.svelte';

  const hash = location.hash;
  const code = new URLSearchParams(hash.includes('?') ? hash.slice(hash.indexOf('?') + 1) : '').get('code') ?? '';

  let maintained = $state<string[] | null>(null);
  let hints = $state<Record<string, unknown>>({});
  let result = $state<'approved' | 'denied' | null>(null);

  void api
    .get<Page<Project>>('/projects?limit=500')
    .then((p) => (maintained = p.items.map((x) => x.name).filter((n) => canMaintain(session.me, n))))
    .catch(() => (maintained = []));
  // The kit's form state carries no hints, so the defaults read them here (kit problem 11).
  if (code)
    void api.get<{ hints: Record<string, unknown> }>(`/device/${code}`).then(
      (r) => (hints = r.hints ?? {}),
      () => {},
    );

  /** Fills the fields the person has not touched with the defaults (once the projects and hints are known). */
  function prefill(values: Record<string, unknown>) {
    return () => {
      if (maintained === null) return;
      for (const [k, v] of Object.entries(deviceDefaults(hints, maintained)))
        if (values[k] === undefined || values[k] === '') values[k] = v;
    };
  }
</script>

{#if result === 'approved'}
  <Status kind="success">
    Approved. The script receives its deploy token on its next check; you can close this page.
  </Status>
{:else if result === 'denied'}
  <Status kind="info">Denied. The script gets no token.</Status>
{:else}
  <DeviceApprove client={api} {code} ondone={(r) => (result = r)}>
    {#snippet fields({ values, errors }: DeviceFormState)}
      <div class="stack" {@attach prefill(values)}>
        {#if maintained !== null && maintained.length === 0}
          <Status kind="warning">
            You maintain no project, so you cannot give this script a deploy token. Ask a maintainer of the project to
            approve the code.
          </Status>
        {/if}
        <Field label="Project" error={errors.project}>
          {#snippet children({ id, describedby, invalid })}
            <select
              {id}
              class="input"
              aria-describedby={describedby}
              aria-invalid={invalid}
              value={values.project ?? ''}
              onchange={(e) => (values.project = e.currentTarget.value)}
            >
              <option value="" disabled>Choose a project</option>
              {#each maintained ?? [] as name (name)}<option value={name}>{name}</option>{/each}
            </select>
          {/snippet}
        </Field>
        <Field label="Access" help="No more than the script asked for." error={errors.access}>
          {#snippet children({ id, describedby, invalid })}
            <select
              {id}
              class="input"
              aria-describedby={describedby}
              aria-invalid={invalid}
              value={values.access ?? 'read'}
              onchange={(e) => (values.access = e.currentTarget.value)}
            >
              <option value="read">read (download only)</option>
              <option value="publish">publish</option>
            </select>
          {/snippet}
        </Field>
        <Field label="Token name" help="Empty: “Device token” and today's date." error={errors.name}>
          {#snippet children({ id, describedby, invalid })}
            <input
              {id}
              class="input"
              maxlength="60"
              placeholder="e.g. game server"
              aria-describedby={describedby}
              aria-invalid={invalid}
              value={values.name ?? ''}
              oninput={(e) => (values.name = e.currentTarget.value)}
            />
          {/snippet}
        </Field>
        <Field label="Lifetime in days" error={errors.days}>
          {#snippet children({ id, describedby, invalid })}
            <input
              {id}
              class="input input-narrow"
              type="number"
              min="1"
              max="365"
              aria-describedby={describedby}
              aria-invalid={invalid}
              value={values.days ?? ''}
              oninput={(e) => (values.days = e.currentTarget.value === '' ? '' : Number(e.currentTarget.value))}
            />
          {/snippet}
        </Field>
      </div>
    {/snippet}
  </DeviceApprove>
{/if}
