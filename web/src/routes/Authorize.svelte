<script lang="ts">
  // Consent page of the OAuth flow (FR-097, FR-107): the signed-in person approves or denies an agent,
  // which then acts with their rights within the requested scope.
  import { consentQuery, isLocalRedirect, type ConsentRequest } from '../lib/agents';
  import { href } from '../lib/router';
  import { api } from '../lib/session.svelte';
  import Button from '../ui/Button.svelte';
  import Icon from '../ui/Icon.svelte';
  import PageHead from '../ui/PageHead.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';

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

<PageHead title="Connect an agent" />
{#if error && !request}
  <Status>{error}</Status>
  <div class="row"><Button icon="boxes" href={href()}>Back to projects</Button></div>
{:else if request}
  <div class="panel stack consent">
    <p class="ask">
      <Icon name="bot" size={20} />
      <span>
        <strong>{request.client_name}</strong> wants to
        <strong class="accent">{request.scope === 'read' ? 'read' : 'publish with'}</strong> PublisherMCP as you.
      </span>
    </p>
    {#if request.scope === 'read'}
      <p>
        If you allow it, the agent can read the projects, versions and changelogs you can read.
        <strong>It cannot change anything.</strong>
      </p>
    {:else}
      <p>
        If you allow it, the agent acts <strong>with your rights</strong>: it reads what you can read, registers projects, and
        publishes, yanks or deletes versions and changes release policies and changelog rules in projects you maintain.
      </p>
      <p class="status status-warning">
        <Icon name="triangle-alert" /><strong class="warn">It can publish, yank and delete versions in your name.</strong>
      </p>
      <p>It cannot change members, deploy tokens, settings or listeners.</p>
    {/if}
    <p>You can revoke it any time under your <a href={href('account')}>account</a>.</p>
    <p class="muted">
      <Icon name="external-link" /> You return to <code>{request.redirect_host}</code> afterwards{isLocalRedirect(request.redirect_host)
        ? ' (an app on this computer)'
        : ''}.
    </p>
    {#if error}<Status>{error}</Status>{/if}
    {#if request.error}
      <Status>This request cannot be approved: {request.error}</Status>
      <div class="form-actions">
        <Button icon="external-link" onclick={() => decide('deny')} disabled={busy}>Return to the agent</Button>
      </div>
    {:else}
      <div class="form-actions">
        <Button icon="x" onclick={() => decide('deny')} disabled={busy}>Deny</Button>
        <Button icon="check" variant="primary" onclick={() => decide('approve')} disabled={busy}>Allow</Button>
      </div>
    {/if}
  </div>
{:else}
  <Skeleton kind="block" count={1} label="Loading the request…" />
{/if}

<style>
  .consent {
    max-width: 40rem;
  }
  .ask {
    display: flex;
    align-items: flex-start;
    gap: var(--space-2);
    font-size: var(--text-lg);
  }
  .ask :global(.icon) {
    margin-top: 2px;
  }
</style>
