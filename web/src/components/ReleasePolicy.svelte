<script lang="ts">
  // A project's release policy (FR-094): shown to everyone, editable by maintainers and admins.
  import { untrack } from 'svelte';
  import { actorLabel } from '../lib/browse';
  import {
    defaultPolicy,
    policyBody,
    policySummary,
    releasePolicyPath,
    TRIGGERS_PATH,
    VERSIONINGS,
    type ReleasePolicy,
    type ReleasePolicyView,
    type TriggerView,
  } from '../lib/releasepolicy';
  import { api } from '../lib/session.svelte';
  import { toast } from '../lib/toast.svelte';
  import Button from '../ui/Button.svelte';
  import Empty from '../ui/Empty.svelte';
  import Field from '../ui/Field.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';

  let { project, canEdit }: { project: string; canEdit: boolean } = $props();

  let view = $state<ReleasePolicyView | null>(null);
  let catalog = $state<TriggerView[]>([]);
  let draft = $state<ReleasePolicy | null>(null);
  let error = $state('');
  let saving = $state(false);

  $effect(() => {
    const name = project;
    untrack(() => void load(name));
  });

  async function load(name: string) {
    try {
      const [v, triggers] = await Promise.all([
        api.get<ReleasePolicyView>(releasePolicyPath(name)),
        api.get<{ items: TriggerView[] }>(TRIGGERS_PATH),
      ]);
      view = v;
      catalog = triggers.items;
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  function edit() {
    draft = { ...(view?.policy ?? defaultPolicy()) };
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!draft) return;
    saving = true;
    try {
      view = await api.put<ReleasePolicyView>(releasePolicyPath(project), policyBody(draft));
      draft = null;
      error = '';
      toast('Release policy saved.');
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }
</script>

<section class="stack" aria-labelledby="policy-heading">
  <div class="section-head">
    <h2 id="policy-heading">Releases</h2>
    {#if canEdit && !draft && view}
      <Button icon={view.configured ? 'pencil' : 'settings'} onclick={edit}>{view.configured ? 'Change' : 'Configure'}</Button>
    {/if}
  </div>
  {#if view?.configured && view.policy}
    <div class="panel stack-sm">
      <p><strong>{policySummary(view.policy, catalog)}</strong></p>
      {#if view.policy.updated_by}<p class="muted" title={view.policy.updated_by}>Set by {actorLabel(view.policy.updated_by)}.</p>{/if}
    </div>
  {:else if view}
    <Empty><strong>Not configured:</strong> agents ask how to release on their next release and release only when asked until then.</Empty>
  {:else if !error}
    <Skeleton kind="rows" count={1} label="Loading release policy…" />
  {/if}
  {#if error}<Status>{error}</Status>{/if}

  {#if draft}
    {@const d = draft}
    <form class="panel stack" onsubmit={save} aria-label="Release policy">
      <Field label="When to release">
        {#snippet children({ id })}
          <select {id} class="input" bind:value={d.trigger}>
            {#each catalog as t (t.name)}<option value={t.name}>{t.name}: {t.description}{t.builtin ? '' : ` (added by ${t.created_by})`}</option>{/each}
          </select>
        {/snippet}
      </Field>
      <div class="form-grid">
        <Field label="Channel">
          {#snippet children({ id })}
            <select {id} class="input" bind:value={d.channel}>
              {#each ['alpha', 'beta', 'rc', 'release'] as c (c)}<option value={c}>{c}</option>{/each}
            </select>
          {/snippet}
        </Field>
        <Field label="Version">
          {#snippet children({ id })}
            <select {id} class="input" bind:value={d.versioning}>
              {#each VERSIONINGS as v (v.value)}<option value={v.value}>{v.label}</option>{/each}
            </select>
          {/snippet}
        </Field>
      </div>
      <label class="check">
        <input type="checkbox" bind:checked={d.review} />
        Changelog waits for approval
      </label>
      <div class="form-actions">
        <Button icon="x" onclick={() => (draft = null)} disabled={saving}>Cancel</Button>
        <Button icon="check" variant="primary" type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
      </div>
    </form>
  {/if}
</section>
