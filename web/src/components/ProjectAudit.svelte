<script lang="ts">
  // The project's audit entries (FR-105): who changed what, newest first.
  import { projectAuditPath, type AuditEntry } from '../lib/access';
  import { relativeTime } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';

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

<section aria-labelledby="history-heading">
  <h2 id="history-heading">History</h2>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if loaded && entries.length === 0}
    <p class="muted">Nothing recorded yet.</p>
  {:else}
    <ul>
      {#each entries as e (e.id)}
        <li>
          <span class="when" title={new Date(e.at).toLocaleString()}>{relativeTime(e.at)}</span>
          <code>{e.action}</code> <span>{e.target}</span> <span class="muted">by {e.actor}</span>
        </li>
      {/each}
    </ul>
    {#if cursor}<button onclick={() => load(true)} disabled={busy}>{busy ? 'Loading…' : 'Older entries'}</button>{/if}
  {/if}
</section>

<style>
  section {
    margin-top: 2rem;
  }
  h2 {
    font-size: 1.15rem;
  }
  ul {
    list-style: none;
    padding: 0;
  }
  li {
    padding: 0.25rem 0;
    border-bottom: 1px solid var(--border);
  }
  .when {
    display: inline-block;
    min-width: 7rem;
    color: var(--muted);
  }
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
</style>
