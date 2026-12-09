<script lang="ts">
  // The shared release trigger catalog (FR-098, FR-099): authors and usage; edit and delete custom ones.
  import { TRIGGERS_PATH, triggerPath, type TriggerView } from '../lib/releasepolicy';
  import { api } from '../lib/session.svelte';

  let triggers = $state<TriggerView[] | null>(null);
  let error = $state('');
  let editing = $state<{ name: string; description: string } | null>(null);
  let busy = $state(false);

  async function load() {
    try {
      triggers = (await api.get<{ items: TriggerView[] }>(TRIGGERS_PATH)).items;
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void load();

  async function run(action: () => Promise<unknown>) {
    busy = true;
    try {
      await action();
      editing = null;
      await load();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault();
    const e = editing;
    if (e) void run(() => api.patch(triggerPath(e.name), { description: e.description }));
  }

  function remove(t: TriggerView) {
    if (confirm(`Delete the release trigger ${t.name}? Agents can no longer choose it.`)) void run(() => api.del(triggerPath(t.name)));
  }
</script>

<section aria-labelledby="triggers-heading">
  <h2 id="triggers-heading">Release triggers</h2>
  <p class="muted">
    The choices agents offer for "when to release". Agents add a trigger when none fits your rule (after asking you); every
    project can use it then. Built-in triggers cannot change.
  </p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if triggers}
    <ul>
      {#each triggers as t (t.name)}
        <li>
          <div class="head">
            <code>{t.name}</code>
            <span class="muted">
              {t.builtin ? 'built-in' : `added by ${t.created_by}`} · {t.used_by.length
                ? `used by ${t.used_by.join(', ')}`
                : 'not used'}
            </span>
            {#if !t.builtin && editing?.name !== t.name}
              <button onclick={() => (editing = { name: t.name, description: t.description })} disabled={busy}>Edit</button>
              <button
                class="danger"
                onclick={() => remove(t)}
                disabled={busy || t.used_by.length > 0}
                title={t.used_by.length ? 'Used by a release policy' : undefined}>Delete</button
              >
            {/if}
          </div>
          {#if editing?.name === t.name}
            <form onsubmit={save} aria-label={`Edit ${t.name}`}>
              <input aria-label="Description" maxlength="200" bind:value={editing.description} />
              <button type="button" onclick={() => (editing = null)} disabled={busy}>Cancel</button>
              <button type="submit" disabled={busy}>Save</button>
            </form>
          {:else}
            <p>{t.description}</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .muted {
    color: var(--muted);
  }
  .error,
  .danger {
    color: var(--danger);
  }
  ul {
    list-style: none;
    padding: 0;
  }
  li {
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--border);
  }
  li p {
    margin: 0.25rem 0 0;
  }
  .head,
  form {
    display: flex;
    gap: 0.6rem;
    align-items: center;
    flex-wrap: wrap;
  }
  input {
    flex: 1;
    min-width: 16rem;
    font: inherit;
    padding: 0.35rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
</style>
