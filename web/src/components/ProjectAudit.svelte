<script lang="ts">
  // The project's audit entries (FR-105): who changed what, newest first.
  import { projectAuditPath, type AuditEntry } from '../lib/access';
  import { actorLabel } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';
  import Empty from '../ui/Empty.svelte';
  import Pager from '../ui/Pager.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';
  import Time from '../ui/Time.svelte';

  let { project }: { project: string } = $props();

  let entries = $state<AuditEntry[]>([]);
  let cursor = $state<string | null>(null);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');

  async function load(more: boolean) {
    busy = true;
    try {
      const page = await api.get<Page<AuditEntry>>(projectAuditPath(project, more ? cursor : null));
      entries = more ? [...entries, ...page.items] : page.items;
      cursor = page.next_cursor;
      loaded = true;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void project;
    void load(false);
  });
</script>

<section class="stack" aria-labelledby="history-heading">
  <h2 id="history-heading">History</h2>
  {#if error}<Status>{error}</Status>{/if}
  {#if loaded && entries.length === 0}
    <Empty>Nothing recorded yet.</Empty>
  {:else if loaded}
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr><th scope="col">When</th><th scope="col">Action</th><th scope="col">Target</th><th scope="col">By</th></tr>
        </thead>
        <tbody>
          {#each entries as e (e.id)}
            <tr>
              <td data-label="When" class="nowrap muted"><Time iso={e.at} /></td>
              <td data-label="Action"><code>{e.action}</code></td>
              <td data-label="Target" class="mono">{e.target}</td>
              <td data-label="By" title={e.actor}>{actorLabel(e.actor)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if cursor}<Pager what="entries" {busy} onclick={() => load(true)} />{/if}
  {:else if !error}
    <Skeleton kind="rows" count={4} label="Loading history…" />
  {/if}
</section>
