<script lang="ts">
  import CopyButton from '../components/CopyButton.svelte';
  import { timeUntil, versionPath, type ProjectTokenView, type TrashView } from '../lib/admin';
  import { api } from '../lib/session.svelte';

  let trash = $state<TrashView | null>(null);
  let error = $state('');
  let busy = $state('');
  let issued = $state<ProjectTokenView | null>(null);

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function load() {
    error = '';
    try {
      trash = await api.get<TrashView>('/trash');
    } catch (e) {
      error = message(e);
    }
  }

  async function act(key: string, fn: () => Promise<unknown>) {
    busy = key;
    error = '';
    try {
      await fn();
      await load();
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  function restoreVersion(project: string, version: string) {
    void act(`v-${project}@${version}`, () => api.post(`${versionPath(project, version)}/restore`));
  }

  function purgeVersion(project: string, version: string) {
    if (!confirm(`Delete ${project} ${version} permanently? This cannot be undone.`)) return;
    void act(`p-${project}@${version}`, () => api.del(`${versionPath(project, version)}?purge=true`));
  }

  function restoreProject(name: string) {
    void act(`r-${name}`, async () => {
      issued = await api.post<ProjectTokenView>(`/projects/${encodeURIComponent(name)}/restore`);
    });
  }

  function when(iso: string): string {
    return new Date(iso).toLocaleString();
  }

  void load();
</script>

<h1>Trash</h1>
<p class="lead">Trashed projects and versions can be restored until their purge time; then they are deleted for good.</p>

{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if issued}
  <div class="secret" role="status">
    <p>
      Project <strong>{issued.project.name}</strong> is restored with a new token. Give it to the project's agent for
      <code>.publisher/credentials</code>; it is not shown again.
    </p>
    <code>{issued.token}</code>
    <CopyButton text={issued.token} label="Copy token" title="New token of {issued.project.name}" />
    <button class="link" onclick={() => (issued = null)}>Done</button>
  </div>
{/if}

{#if trash}
  <section aria-labelledby="trash-projects">
    <h2 id="trash-projects">Projects</h2>
    {#if trash.projects.length === 0}
      <p class="muted">No trashed projects.</p>
    {:else}
      <table>
        <thead><tr><th>Project</th><th>Trashed</th><th>Purged</th><th><span class="sr-only">Actions</span></th></tr></thead>
        <tbody>
          {#each trash.projects as p (p.name)}
            <tr>
              <td><strong>{p.display_name}</strong> <code>{p.name}</code></td>
              <td>{p.trashed_at ? when(p.trashed_at) : ''}</td>
              <td title={p.purge_at ? when(p.purge_at) : ''}>{p.purge_at ? timeUntil(p.purge_at) : ''}</td>
              <td><button onclick={() => restoreProject(p.name)} disabled={busy === `r-${p.name}`}>Restore</button></td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </section>

  <section aria-labelledby="trash-versions">
    <h2 id="trash-versions">Versions</h2>
    {#if trash.versions.length === 0}
      <p class="muted">No trashed versions.</p>
    {:else}
      <table>
        <thead><tr><th>Version</th><th>Was</th><th>Trashed</th><th>Purged</th><th><span class="sr-only">Actions</span></th></tr></thead>
        <tbody>
          {#each trash.versions as v (v.project + '@' + v.version)}
            <tr>
              <td><code>{v.project}</code> {v.version}</td>
              <td>{v.prior_state}</td>
              <td>{when(v.trashed_at)}</td>
              <td title={when(v.purge_at)}>{timeUntil(v.purge_at)}</td>
              <td class="row-actions">
                <button onclick={() => restoreVersion(v.project, v.version)} disabled={busy !== ''}>Restore</button>
                <button class="danger" onclick={() => purgeVersion(v.project, v.version)} disabled={busy !== ''}>Delete now</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </section>
{/if}

<style>
  .lead,
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
  .danger {
    color: var(--danger);
  }
  h2 {
    font-size: 1.15rem;
    margin-top: 1.5rem;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    text-align: left;
    padding: 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .row-actions {
    display: flex;
    gap: 0.5rem;
  }
  .secret {
    margin: 1rem 0;
    padding: 0.75rem 1rem;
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
  .link {
    border: none;
    background: none;
    color: var(--accent);
    text-decoration: underline;
    cursor: pointer;
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
</style>
