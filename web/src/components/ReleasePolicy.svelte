<script lang="ts">
  // A project's release policy (FR-094): shown to everyone, editable when signed in.
  import { untrack } from 'svelte';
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
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }
</script>

<section class="policy" aria-labelledby="policy-heading">
  <h2 id="policy-heading">Releases</h2>
  {#if view?.configured && view.policy}
    <p>{policySummary(view.policy, catalog)}</p>
    {#if view.policy.updated_by}<p class="muted">Set by {view.policy.updated_by}.</p>{/if}
  {:else if view}
    <p class="muted">Not configured: agents ask how to release on their next release and release only when asked until then.</p>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}

  {#if canEdit && !draft && view}
    <button onclick={edit}>{view.configured ? 'Change' : 'Configure'}</button>
  {/if}
  {#if draft}
    <form onsubmit={save} aria-label="Release policy">
      <label>
        When to release
        <select bind:value={draft.trigger}>
          {#each catalog as t (t.name)}<option value={t.name}
              >{t.name}: {t.description}{t.builtin ? '' : ` (added by ${t.created_by})`}</option
            >{/each}
        </select>
      </label>
      <label>
        Channel
        <select bind:value={draft.channel}>
          {#each ['alpha', 'beta', 'rc', 'release'] as c (c)}<option value={c}>{c}</option>{/each}
        </select>
      </label>
      <label>
        Version
        <select bind:value={draft.versioning}>
          {#each VERSIONINGS as v (v.value)}<option value={v.value}>{v.label}</option>{/each}
        </select>
      </label>
      <label class="check">
        <input type="checkbox" bind:checked={draft.review} />
        Changelog waits for my approval
      </label>
      <div class="actions">
        <button type="button" onclick={() => (draft = null)} disabled={saving}>Cancel</button>
        <button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</button>
      </div>
    </form>
  {/if}
</section>

<style>
  .policy {
    margin: 1rem 0;
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  h2 {
    margin: 0 0 0.5rem;
    font-size: 1.1rem;
  }
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
  form {
    display: grid;
    gap: 0.6rem;
    max-width: 30rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  label.check {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
  select {
    font: inherit;
    padding: 0.4rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
  }
</style>
