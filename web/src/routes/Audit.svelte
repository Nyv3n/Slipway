<script lang="ts">
  import { detailsText, type AuditEntry } from '../lib/admin';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';
  import Empty from '../ui/Empty.svelte';
  import PageHead from '../ui/PageHead.svelte';
  import Pager from '../ui/Pager.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';
  import Time from '../ui/Time.svelte';

  let entries = $state<AuditEntry[]>([]);
  let cursor = $state<string | null>(null);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state('');

  async function load(more = false) {
    error = '';
    busy = true;
    try {
      const path = more && cursor ? `/audit?cursor=${encodeURIComponent(cursor)}` : '/audit';
      const page = await api.get<Page<AuditEntry>>(path);
      entries = more ? [...entries, ...page.items] : page.items;
      cursor = page.next_cursor;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loaded = true;
      busy = false;
    }
  }

  void load();
</script>

<PageHead title="Audit log">
  {#snippet lead()}Every change, <strong>who made it and when</strong>, newest first.{/snippet}
</PageHead>

{#if error}<Status>{error}</Status>{/if}

{#if !loaded}
  <Skeleton kind="rows" count={8} label="Loading the audit log…" />
{:else if entries.length === 0 && !error}
  <Empty>No entries yet.</Empty>
{:else if entries.length > 0}
  <div class="table-wrap">
    <table class="table table-stack">
      <thead>
        <tr><th scope="col">Time</th><th scope="col">Actor</th><th scope="col">Action</th><th scope="col">Target</th><th scope="col">Details</th></tr>
      </thead>
      <tbody>
        {#each entries as e (e.id)}
          <tr>
            <td data-label="Time" class="nowrap"><Time iso={e.at} mode="exact" /></td>
            <td data-label="Actor"><code>{e.actor}</code></td>
            <td data-label="Action"><strong>{e.action}</strong></td>
            <td data-label="Target"><code>{e.target}</code></td>
            <td data-label="Details" class="muted">{detailsText(e.details)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {#if cursor}<Pager what="entries" {busy} onclick={() => load(true)} />{/if}
{/if}
