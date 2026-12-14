<script lang="ts">
  import { Button, Empty, PageHead, Skeleton, Status, Tag, Time } from '@webmcp-kit/ui';
  import { timeUntil } from '@webmcp-kit/ui/lib/time';
  import { versionPath, type TrashView } from '../lib/admin';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { api } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  let trash = $state<TrashView | null>(null);
  let error = $state('');
  let busy = $state('');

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

  async function act(key: string, fn: () => Promise<unknown>, done: string) {
    busy = key;
    error = '';
    try {
      await fn();
      await load();
      toast(done);
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  function restoreVersion(project: string, version: string) {
    void act(
      `v-${project}@${version}`,
      () => api.post(`${versionPath(project, version)}/restore`),
      `${project} ${version} restored.`,
    );
  }

  async function purgeVersion(project: string, version: string) {
    const ok = await confirmAction({
      title: 'Delete version now',
      question: 'Delete {} permanently?',
      object: `${project} ${version}`,
      consequence: 'This cannot be undone.',
      severity: 'danger',
      confirm: 'Delete now',
      icon: 'trash-2',
    });
    if (!ok) return;
    void act(
      `p-${project}@${version}`,
      () => api.del(`${versionPath(project, version)}?purge=true`),
      `${project} ${version} deleted.`,
    );
  }

  function restoreProject(name: string) {
    void act(`r-${name}`, () => api.post(`/projects/${encodeURIComponent(name)}/restore`), `${name} restored.`);
  }

  void load();
</script>

<PageHead title="Trash">
  {#snippet lead()}
    Trashed projects and versions can be restored until their purge time; <strong>
      then they are deleted for good
    </strong>.
  {/snippet}
</PageHead>

{#if error}<Status>{error}</Status>{/if}

{#if trash}
  <section class="stack" aria-labelledby="trash-projects">
    <h2 id="trash-projects">Projects</h2>
    {#if trash.projects.length === 0}
      <Empty>No trashed projects.</Empty>
    {:else}
      <div class="table-wrap">
        <table class="table table-stack">
          <thead>
            <tr>
              <th scope="col">Project</th><th scope="col">Trashed</th><th scope="col">Purged</th>
              <th scope="col"><span class="sr-only">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {#each trash.projects as p (p.name)}
              <tr>
                <td data-label="Project"><strong>{p.display_name}</strong> <code>{p.name}</code></td>
                <td data-label="Trashed">
                  {#if p.trashed_at}<Time iso={p.trashed_at} mode="exact" />{/if}
                </td>
                <td data-label="Purged">
                  {#if p.purge_at}<Time iso={p.purge_at} mode="until" />{/if}
                </td>
                <td class="actions">
                  <Button icon="rotate-ccw" size="sm" onclick={() => restoreProject(p.name)} disabled={busy !== ''}>
                    Restore
                  </Button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>

  <section class="stack" aria-labelledby="trash-versions">
    <h2 id="trash-versions">Versions</h2>
    {#if trash.versions.length === 0}
      <Empty>No trashed versions.</Empty>
    {:else}
      <div class="table-wrap">
        <table class="table table-stack">
          <thead>
            <tr>
              <th scope="col">Version</th><th scope="col">Was</th><th scope="col">Trashed</th><th scope="col">
                Purged
              </th>
              <th scope="col"><span class="sr-only">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {#each trash.versions as v (v.project + '@' + v.version)}
              <tr>
                <td data-label="Version"><code>{v.project}</code> <strong class="mono">{v.version}</strong></td>
                <td data-label="Was"><Tag>{v.prior_state}</Tag></td>
                <td data-label="Trashed"><Time iso={v.trashed_at} mode="exact" /></td>
                <td data-label="Purged"><Time iso={v.purge_at} mode="until" /></td>
                <td class="actions">
                  <div class="row">
                    <Button
                      icon="rotate-ccw"
                      size="sm"
                      onclick={() => restoreVersion(v.project, v.version)}
                      disabled={busy !== ''}
                    >
                      Restore
                    </Button>
                    <Button
                      icon="trash-2"
                      size="sm"
                      variant="danger"
                      onclick={() => purgeVersion(v.project, v.version)}
                      disabled={busy !== ''}
                    >
                      Delete now
                    </Button>
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>
{:else if !error}
  <Skeleton kind="rows" count={4} label="Loading the trash…" />
{/if}
