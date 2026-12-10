<script lang="ts">
  // The person's approved agents with revoke (FR-097, FR-107); admins see everyone's.
  import type { AgentView } from '../lib/agents';
  import { confirmAction } from '../lib/confirm.svelte';
  import { api } from '../lib/session.svelte';
  import { toast } from '../lib/toast.svelte';
  import Button from '../ui/Button.svelte';
  import Empty from '../ui/Empty.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';
  import Tag from '../ui/Tag.svelte';
  import Time from '../ui/Time.svelte';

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
    const ok = await confirmAction({
      title: 'Revoke agent',
      question: 'Revoke {}?',
      object: a.client_name,
      consequence: 'It loses access immediately and must be approved again.',
      severity: 'danger',
      confirm: 'Revoke',
      icon: 'ban',
    });
    if (!ok) return;
    busy = a.id;
    try {
      await api.del(`/agents/${a.id}`);
      await load();
      toast(`${a.client_name} revoked.`);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = 0;
    }
  }
</script>

<section class="stack" aria-labelledby="agents-heading">
  <h2 id="agents-heading">Connected agents</h2>
  <p class="muted">
    Agents connect once with your approval and then act <strong>with your rights</strong>, limited to the scope you granted.
    Revoking ends their access immediately.
  </p>
  {#if error}<Status>{error}</Status>{/if}
  {#if agents && agents.length === 0}
    <Empty>No agents are connected.</Empty>
  {:else if agents}
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">Agent</th><th scope="col">Scope</th><th scope="col">For</th><th scope="col">Approved</th>
            <th scope="col">Last used</th>
            <th scope="col"><span class="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each agents as a (a.id)}
            <tr>
              <td data-label="Agent"><strong>{a.client_name}</strong></td>
              <td data-label="Scope"><Tag>{a.scope}</Tag></td>
              <td data-label="For" class="muted">{a.owner}</td>
              <td data-label="Approved" class="muted"><Time iso={a.created_at} /></td>
              <td data-label="Last used" class="muted"><Time iso={a.last_used_at} /></td>
              <td class="actions">
                <Button icon="ban" size="sm" variant="danger" onclick={() => revoke(a)} disabled={busy === a.id}>Revoke</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if !error}
    <Skeleton kind="rows" count={2} label="Loading agents…" />
  {/if}
</section>
