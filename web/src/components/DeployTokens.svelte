<script lang="ts">
  // Deploy tokens of a project (FR-108), for maintainers: servers and CI read or publish with them.
  // A new token is shown once.
  import CopyButton from './CopyButton.svelte';
  import { daysLeft, deployTokenPath, deployTokensPath, type DeployToken, type NewDeployToken, type TokenScope } from '../lib/access';
  import { relativeTime } from '../lib/browse';
  import { api } from '../lib/session.svelte';

  let { project }: { project: string } = $props();

  let tokens = $state<DeployToken[] | null>(null);
  let created = $state<NewDeployToken | null>(null);
  let error = $state('');
  let name = $state('');
  let scope = $state<TokenScope>('read');
  let days = $state(90);
  let busy = $state(false);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function load() {
    try {
      tokens = (await api.get<{ items: DeployToken[] }>(deployTokensPath(project))).items;
    } catch (e) {
      error = message(e);
    }
  }
  $effect(() => {
    void project;
    void load();
  });

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      created = await api.post<NewDeployToken>(deployTokensPath(project), { name: name.trim(), scope, expires_in_days: days });
      name = '';
      await load();
    } catch (err) {
      error = message(err);
    } finally {
      busy = false;
    }
  }

  async function revoke(t: DeployToken) {
    if (!confirm(`Revoke ${t.name}? Servers using it lose access immediately.`)) return;
    busy = true;
    error = '';
    try {
      await api.del(deployTokenPath(project, t.id));
      if (created?.id === t.id) created = null;
      await load();
    } catch (err) {
      error = message(err);
    } finally {
      busy = false;
    }
  }
</script>

<section aria-labelledby="tokens-heading">
  <h2 id="tokens-heading">Deploy tokens</h2>
  <p class="muted">
    For servers and CI: send <code>Authorization: Bearer pmd_…</code> to the REST API. <em>read</em> lists and downloads
    this project's versions; <em>publish</em> also publishes.
  </p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if created}
    <div class="secret" role="status">
      <p>New token <strong>{created.name}</strong>, shown only now:</p>
      <code>{created.token}</code>
      <CopyButton text={created.token} label="Copy token" title="Deploy token {created.name}" />
      <button onclick={() => (created = null)}>Done</button>
    </div>
  {/if}
  {#if tokens && tokens.length > 0}
    <table>
      <thead>
        <tr><th scope="col">Name</th><th scope="col">Scope</th><th scope="col">Created</th><th scope="col">Last used</th><th scope="col">Expires</th><th></th></tr>
      </thead>
      <tbody>
        {#each tokens as t (t.id)}
          <tr>
            <td>{t.name} <code class="muted">…{t.hint}</code></td>
            <td>{t.scope}</td>
            <td class="muted">{relativeTime(t.created_at)}{t.created_by ? ` by ${t.created_by}` : ''}</td>
            <td class="muted">{t.last_used_at ? relativeTime(t.last_used_at) : 'never'}</td>
            <td title={new Date(t.expires_at).toLocaleString()}>in {daysLeft(t.expires_at)} days</td>
            <td><button class="danger" onclick={() => revoke(t)} disabled={busy}>Revoke</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else if tokens}
    <p class="muted">No deploy tokens.</p>
  {/if}
  <form class="add" onsubmit={create}>
    <label>Name <input bind:value={name} placeholder="e.g. game server" required maxlength="100" disabled={busy} /></label>
    <label>
      Scope
      <select bind:value={scope} disabled={busy}>
        <option value="read">read</option>
        <option value="publish">publish</option>
      </select>
    </label>
    <label>Expires in days <input type="number" min="1" max="365" bind:value={days} required disabled={busy} /></label>
    <button type="submit" disabled={busy}>Create token</button>
  </form>
</section>

<style>
  section {
    margin-top: 2rem;
  }
  h2 {
    font-size: 1.15rem;
  }
  table {
    border-collapse: collapse;
    width: 100%;
  }
  th,
  td {
    text-align: left;
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .muted {
    color: var(--muted);
  }
  .add {
    display: flex;
    gap: 0.75rem;
    align-items: end;
    flex-wrap: wrap;
    margin-top: 0.75rem;
  }
  .add label {
    display: grid;
    gap: 0.2rem;
  }
  .add input[type='number'] {
    width: 6rem;
  }
  .secret {
    margin: 0.75rem 0;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--warning);
    border-radius: 6px;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: center;
  }
  .secret p {
    margin: 0;
    width: 100%;
  }
  .error,
  .danger {
    color: var(--danger);
  }
</style>
