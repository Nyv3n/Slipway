<script lang="ts">
  // The person's approved agents with revoke (FR-097, FR-107); admins see everyone's.
  import type { AgentView } from '../lib/agents';
  import { relativeTime } from '../lib/browse';
  import { api } from '../lib/session.svelte';

  let agents = $state<AgentView[] | null>(null);
  let error = $state('');
  let busy = $state(0);

  async function load() {
    try {
      agents = (await api.get<{ items: AgentView[] }>('/agents')).items;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void load();

  async function revoke(a: AgentView) {
    if (!confirm(`Revoke ${a.client_name}? It loses access immediately and must be approved again.`)) return;
    busy = a.id;
    try {
      await api.del(`/agents/${a.id}`);
      await load();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = 0;
    }
  }
</script>

<section aria-labelledby="agents-heading">
  <h2 id="agents-heading">Connected agents</h2>
  <p class="muted">
    Agents connect once with your approval and then act with your rights, limited to the scope you granted. Revoking
    ends their access immediately.
  </p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if agents && agents.length === 0}
    <p class="muted">No agents are connected.</p>
  {:else if agents}
    <ul>
      {#each agents as a (a.id)}
        <li>
          <strong>{a.client_name}</strong>
          <span class="muted"
            >{a.scope} · for {a.owner} · approved {relativeTime(a.created_at)} · last used {relativeTime(a.last_used_at)}</span
          >
          <button class="danger" onclick={() => revoke(a)} disabled={busy === a.id}>Revoke</button>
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
    display: flex;
    gap: 0.75rem;
    align-items: center;
    flex-wrap: wrap;
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--border);
  }
</style>
