<script lang="ts">
  import { Button, Dialog, Empty, Field, Secret, Skeleton, Status, Tag, Time } from '@webmcp-kit/ui';
  // Deploy tokens of a project, for maintainers: servers and CI read or publish with them.
  // A new token is shown once.
  import {
    daysLeft,
    deployTokenPath,
    deployTokensPath,
    type DeployToken,
    type NewDeployToken,
    type TokenScope,
  } from '../lib/access';
  import { actorLabel } from '../lib/browse';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { api } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  let { project }: { project: string } = $props();

  let tokens = $state<DeployToken[] | null>(null);
  let created = $state<NewDeployToken | null>(null);
  let error = $state('');
  let name = $state('');
  let scope = $state<TokenScope>('read');
  let days = $state(90);
  let busy = $state(false);
  let creating = $state(false);
  let formError = $state('');

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function load() {
    try {
      tokens = (await api.get<{ items: DeployToken[] }>(deployTokensPath(project))).items;
    } catch (e) {
      error = message(e);
    }
  }
  $effect(() => {
    void project;
    void load();
  });

  function startCreate() {
    name = '';
    scope = 'read';
    days = 90;
    formError = '';
    creating = true;
  }

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    formError = '';
    try {
      created = await api.post<NewDeployToken>(deployTokensPath(project), {
        name: name.trim(),
        scope,
        expires_in_days: days,
      });
      creating = false;
      await load();
    } catch (err) {
      formError = message(err);
    } finally {
      busy = false;
    }
  }

  async function revoke(t: DeployToken) {
    const ok = await confirmAction({
      title: 'Revoke deploy token',
      question: 'Revoke {}?',
      object: t.name,
      consequence: 'Servers using it lose access immediately.',
      severity: 'danger',
      confirm: 'Revoke',
      icon: 'ban',
    });
    if (!ok) return;
    busy = true;
    error = '';
    try {
      await api.del(deployTokenPath(project, t.id));
      if (created?.id === t.id) created = null;
      await load();
      toast(`${t.name} revoked.`);
    } catch (err) {
      error = message(err);
    } finally {
      busy = false;
    }
  }
</script>

<section class="stack" aria-labelledby="tokens-heading">
  <h2 id="tokens-heading">Deploy tokens</h2>
  <p class="muted">
    For servers and CI: send <code>Authorization: Bearer swd_…</code> to the REST API. <strong>read</strong> lists and
    downloads this project's versions; <strong>publish</strong> also publishes.
  </p>
  <div><Button icon="plus" variant="primary" onclick={startCreate}>New deploy token</Button></div>
  {#if error}<Status>{error}</Status>{/if}
  {#if created}
    {@const c = created}
    <Secret secret={c.token} copyLabel="Copy token" copyTitle="Deploy token {c.name}" ondone={() => (created = null)}>
      New token <strong>{c.name}</strong>, shown only now:
    </Secret>
  {/if}
  {#if tokens && tokens.length > 0}
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">Name</th><th scope="col">Scope</th><th scope="col">Created</th><th scope="col">
              Last used
            </th>
            <th scope="col">Expires</th>
            <th scope="col"><span class="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each tokens as t (t.id)}
            <tr>
              <td data-label="Name"><strong>{t.name}</strong> <code class="muted">…{t.hint}</code></td>
              <td data-label="Scope"><Tag>{t.scope}</Tag></td>
              <td data-label="Created" class="muted">
                <Time iso={t.created_at} />
                {#if t.created_by}by <span title={t.created_by}>{actorLabel(t.created_by)}</span>{/if}
              </td>
              <td data-label="Last used" class="muted">
                {#if t.last_used_at}<Time iso={t.last_used_at} />{:else}never{/if}
              </td>
              <td data-label="Expires" title={new Date(t.expires_at).toLocaleString()}>
                in {daysLeft(t.expires_at)} days
              </td>
              <td class="actions">
                <Button icon="ban" size="sm" variant="danger" onclick={() => revoke(t)} disabled={busy}>Revoke</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if tokens}
    <Empty>No deploy tokens.</Empty>
  {:else if !error}
    <Skeleton kind="rows" count={2} label="Loading deploy tokens…" />
  {/if}
</section>

{#if creating}
  <Dialog open title="New deploy token" size="sm" onclose={() => (creating = false)}>
    <form id="new-deploy-token" class="stack" onsubmit={create}>
      <Field label="Name">
        {#snippet children({ id })}
          <input
            {id}
            class="input"
            bind:value={name}
            placeholder="e.g. game server"
            required
            maxlength="100"
            disabled={busy}
          />
        {/snippet}
      </Field>
      <Field label="Scope">
        {#snippet children({ id })}
          <select {id} class="input" bind:value={scope} disabled={busy}>
            <option value="read">read</option>
            <option value="publish">publish</option>
          </select>
        {/snippet}
      </Field>
      <Field label="Expires in days">
        {#snippet children({ id })}<input
            {id}
            class="input"
            type="number"
            min="1"
            max="365"
            bind:value={days}
            required
            disabled={busy}
          />{/snippet}
      </Field>
      {#if formError}<Status>{formError}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (creating = false)} disabled={busy}>Cancel</Button>
      <Button icon="plus" variant="primary" type="submit" form="new-deploy-token" disabled={busy}>Create token</Button>
    {/snippet}
  </Dialog>
{/if}
