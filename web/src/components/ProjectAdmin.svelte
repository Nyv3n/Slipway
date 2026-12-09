<script lang="ts">
  import { type ProjectRef, type ProjectTokenView } from '../lib/admin';
  import { href } from '../lib/router';
  import { api } from '../lib/session.svelte';
  import CopyButton from './CopyButton.svelte';

  interface Props {
    project: ProjectRef & { description?: string };
    /** Called after a change, with the updated project (or null once it was moved to the trash). */
    onchange: (project: (ProjectRef & { description?: string }) | null) => void;
  }
  let { project, onchange }: Props = $props();

  const base = $derived(`/projects/${encodeURIComponent(project.name)}`);
  let editing = $state(false);
  let displayName = $state('');
  let description = $state('');
  let error = $state('');
  let busy = $state(false);
  let notice = $state('');
  let issued = $state('');

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function run(fn: () => Promise<void>) {
    busy = true;
    error = '';
    notice = '';
    try {
      await fn();
    } catch (e) {
      error = message(e);
    } finally {
      busy = false;
    }
  }

  function startEdit() {
    displayName = project.display_name;
    description = project.description ?? '';
    editing = true;
  }

  function save(event: SubmitEvent) {
    event.preventDefault();
    void run(async () => {
      const p = await api.patch<ProjectRef & { description?: string }>(base, { display_name: displayName, description });
      editing = false;
      onchange(p);
    });
  }

  function rotate() {
    if (!confirm(`Issue a new token for ${project.name}? The current token stops working immediately.`)) return;
    void run(async () => {
      issued = (await api.post<ProjectTokenView>(`${base}/token`)).token;
    });
  }

  function revoke() {
    if (!confirm(`Revoke the token of ${project.name}? Publishing stops until a new token is issued.`)) return;
    void run(async () => {
      await api.del(`${base}/token`);
      issued = '';
      notice = 'Token revoked. Issue a new token to allow publishing again.';
    });
  }

  function remove() {
    if (!confirm(`Delete ${project.name}? It moves to the trash with all versions and its token is revoked.`)) return;
    void run(async () => {
      await api.del(base);
      onchange(null);
    });
  }
</script>

<section class="admin" aria-labelledby="admin-heading">
  <h2 id="admin-heading">Admin</h2>
  {#if editing}
    <form onsubmit={save}>
      <label>Display name <input bind:value={displayName} required maxlength="100" /></label>
      <label>Description <textarea bind:value={description} maxlength="1000" rows="3"></textarea></label>
      <div class="actions">
        <button type="button" onclick={() => (editing = false)} disabled={busy}>Cancel</button>
        <button type="submit" disabled={busy}>Save</button>
      </div>
    </form>
  {:else}
    <div class="actions">
      <button onclick={startEdit} disabled={busy}>Rename</button>
      <a class="button" href={href('settings')}>Settings</a>
      <button onclick={rotate} disabled={busy}>New token</button>
      <button onclick={revoke} disabled={busy}>Revoke token</button>
      <button class="danger" onclick={remove} disabled={busy}>Delete project</button>
    </div>
  {/if}
  {#if issued}
    <div class="secret" role="status">
      <p>New token for <strong>{project.name}</strong>. Put it in the project's <code>.publisher/credentials</code>; it is not shown again.</p>
      <code>{issued}</code>
      <CopyButton text={issued} label="Copy token" title="New token of {project.name}" />
    </div>
  {/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</section>

<style>
  .admin {
    margin: 1rem 0;
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  h2 {
    margin: 0 0 0.5rem;
    font-size: 1rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
    align-items: center;
  }
  form {
    display: grid;
    gap: 0.5rem;
    max-width: 36rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  input,
  textarea {
    font: inherit;
    padding: 0.4rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .danger,
  .error {
    color: var(--danger);
  }
  .button {
    padding: 0.1rem 0.4rem;
  }
  .secret {
    margin-top: 0.75rem;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--warning);
    border-radius: 6px;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: center;
  }
  .secret p {
    flex-basis: 100%;
    margin: 0;
  }
  code {
    overflow-wrap: anywhere;
  }
</style>
