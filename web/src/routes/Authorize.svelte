<script lang="ts">
  // Consent page of the OAuth flow (FR-097, FR-107): the signed-in person approves or denies an agent,
  // which then acts with their rights within the requested scope.
  import { consentQuery, isLocalRedirect, type ConsentRequest } from '../lib/agents';
  import { api } from '../lib/session.svelte';

  const query = consentQuery(location.hash);
  let request = $state<ConsentRequest | null>(null);
  let error = $state('');
  let busy = $state(false);

  async function load() {
    if (!query) {
      error = 'This page is opened by an agent asking for access; there is no request here.';
      return;
    }
    try {
      request = await api.get<ConsentRequest>(`/oauth/request?${query}`);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void load();

  async function decide(action: 'approve' | 'deny') {
    busy = true;
    error = '';
    try {
      const res = await api.post<{ redirect_to: string }>(`/oauth/${action}`, { query });
      window.location.assign(res.redirect_to);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
      busy = false;
    }
  }
</script>

<h1>Connect an agent</h1>
{#if error}
  <p class="error" role="alert">{error}</p>
{:else if request}
  <div class="card">
    <p class="ask">
      <strong>{request.client_name}</strong> wants to {request.scope === 'read' ? 'read' : 'publish with'} PublisherMCP as
      you.
    </p>
    {#if request.scope === 'read'}
      <p>If you allow it, the agent can read the projects, versions and changelogs you can read. It cannot change anything.</p>
    {:else}
      <p>
        If you allow it, the agent acts with your rights: it reads what you can read, registers projects, and publishes,
        yanks or deletes versions and changes release policies and changelog rules in projects you maintain. It cannot
        change members, deploy tokens, settings or listeners.
      </p>
    {/if}
    <p>You can revoke it any time under your account.</p>
    <p class="muted">
      You return to <code>{request.redirect_host}</code> afterwards{isLocalRedirect(request.redirect_host)
        ? ' (an app on this computer)'
        : ''}.
    </p>
    {#if request.error}
      <p class="error" role="alert">This request cannot be approved: {request.error}</p>
      <button onclick={() => decide('deny')} disabled={busy}>Return to the agent</button>
    {:else}
      <div class="actions">
        <button onclick={() => decide('deny')} disabled={busy}>Deny</button>
        <button class="primary" onclick={() => decide('approve')} disabled={busy}>Allow</button>
      </div>
    {/if}
  </div>
{:else}
  <p class="muted">Loading…</p>
{/if}

<style>
  .card {
    max-width: 36rem;
    padding: 1rem 1.25rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .ask {
    font-size: 1.1rem;
  }
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
  }
  .primary {
    font-weight: 600;
  }
</style>
