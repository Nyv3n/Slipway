<script lang="ts">
  import { detailsText, type AuditEntry } from '../lib/admin';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';

  let entries = $state<AuditEntry[]>([]);
  let cursor = $state<string | null>(null);
  let loaded = $state(false);
  let error = $state('');

  async function load(more = false) {
    error = '';
    try {
      const path = more && cursor ? `/audit?cursor=${encodeURIComponent(cursor)}` : '/audit';
      const page = await api.get<Page<AuditEntry>>(path);
      entries = more ? [...entries, ...page.items] : page.items;
      cursor = page.next_cursor;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loaded = true;
    }
  }

  void load();
</script>

<h1>Audit log</h1>
<p class="lead">Every change, who made it and when, newest first.</p>

{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if loaded && entries.length === 0 && !error}
  <p class="lead">No entries yet.</p>
{:else if entries.length > 0}
  <table>
    <thead><tr><th>Time</th><th>Actor</th><th>Action</th><th>Target</th><th>Details</th></tr></thead>
    <tbody>
      {#each entries as e (e.id)}
        <tr>
          <td>{new Date(e.at).toLocaleString()}</td>
          <td><code>{e.actor}</code></td>
          <td>{e.action}</td>
          <td><code>{e.target}</code></td>
          <td class="details">{detailsText(e.details)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
  {#if cursor}<button onclick={() => load(true)}>Older entries</button>{/if}
{/if}

<style>
  .lead {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
  table {
    width: 100%;
    border-collapse: collapse;
    margin-bottom: 1rem;
  }
  th,
  td {
    text-align: left;
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  .details {
    color: var(--muted);
    font-size: 0.85rem;
    overflow-wrap: anywhere;
  }
</style>
