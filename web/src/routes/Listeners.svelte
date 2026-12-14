<script lang="ts">
  import {
    Badge,
    Button,
    Dialog,
    Empty,
    Field,
    Icon,
    Menu,
    PageHead,
    Pager,
    Secret,
    Skeleton,
    Status,
    Tag,
    Time,
  } from '@webmcp-kit/ui';
  import DiscordFormat from '../components/DiscordFormat.svelte';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import type { Page } from '../lib/guide';
  import {
    attemptLabel,
    canRetry,
    CHANNELS,
    deliveriesPath,
    emptyForm,
    EVENT_TYPES,
    filterSummary,
    formOf,
    listenerPath,
    retryPath,
    toBody,
    toggle,
    type AttemptView,
    type DeliveryView,
    type Kind,
    type ListenerForm,
    type ListenerView,
  } from '../lib/listeners';
  import { api } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  type ProjectItem = { name: string; display_name: string };

  let listeners = $state<ListenerView[]>([]);
  let projects = $state<ProjectItem[]>([]);
  let loaded = $state(false);
  let error = $state('');

  // Editor: null = closed; editingID null = creating.
  let form = $state<ListenerForm | null>(null);
  let editingID = $state<number | null>(null);
  let saving = $state(false);
  let formError = $state('');
  /** A secret shown once after create or rotation. */
  let revealed = $state<{ name: string; secret: string } | null>(null);

  // Delivery log of one listener.
  let logFor = $state<ListenerView | null>(null);
  let deliveries = $state<DeliveryView[]>([]);
  let logCursor = $state<string | null>(null);
  let testResult = $state<{ id: number; attempt: AttemptView } | null>(null);
  let busy = $state<string>(''); // key of the action in progress

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function load() {
    error = '';
    try {
      const [ls, ps] = await Promise.all([
        api.get<Page<ListenerView>>('/listeners'),
        api.get<Page<ProjectItem>>('/projects'),
      ]);
      listeners = ls.items;
      projects = ps.items;
    } catch (e) {
      error = message(e);
    } finally {
      loaded = true;
    }
  }

  function startCreate(kind: Kind) {
    form = emptyForm(kind);
    editingID = null;
    formError = '';
    revealed = null;
  }

  function startEdit(l: ListenerView) {
    form = formOf(l);
    editingID = l.id;
    formError = '';
    revealed = null;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!form) return;
    saving = true;
    formError = '';
    try {
      const creating = editingID === null;
      const body = toBody(form, creating);
      const saved = creating
        ? await api.post<ListenerView>('/listeners', body)
        : await api.put<ListenerView>(listenerPath(editingID as number), body);
      if (saved.secret) revealed = { name: saved.name, secret: saved.secret };
      form = null;
      toast(`Listener ${saved.name} saved.`);
      await load();
    } catch (e) {
      formError = message(e);
    } finally {
      saving = false;
    }
  }

  async function remove(l: ListenerView) {
    const ok = await confirmAction({
      title: 'Delete listener',
      question: 'Delete listener {} and its delivery log?',
      object: l.name,
      consequence: 'It stops receiving events. This cannot be undone.',
      severity: 'danger',
      confirm: 'Delete',
      icon: 'trash-2',
    });
    if (!ok) return;
    busy = `delete-${l.id}`;
    try {
      await api.del(listenerPath(l.id));
      if (logFor?.id === l.id) logFor = null;
      await load();
      toast(`Listener ${l.name} deleted.`);
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  async function sendTest(l: ListenerView) {
    busy = `test-${l.id}`;
    testResult = null;
    try {
      testResult = { id: l.id, attempt: await api.post<AttemptView>(`${listenerPath(l.id)}/test`) };
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  async function openLog(l: ListenerView, more = false) {
    try {
      const page = await api.get<Page<DeliveryView>>(deliveriesPath(l.id, more ? logCursor : null));
      deliveries = more ? [...deliveries, ...page.items] : page.items;
      logCursor = page.next_cursor;
      logFor = l;
    } catch (e) {
      error = message(e);
    }
  }

  async function retry(d: DeliveryView) {
    busy = `retry-${d.id}`;
    try {
      await api.post(retryPath(d.id));
      if (logFor) await openLog(logFor);
      toast('Delivery queued again.');
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  const statusTone = { pending: 'warning', in_flight: 'accent', succeeded: 'success', failed: 'danger' } as const;
  const statusIcon = {
    pending: 'refresh-cw',
    in_flight: 'send',
    succeeded: 'circle-check',
    failed: 'circle-alert',
  } as const;

  void load();
</script>

<PageHead title="Listeners">
  {#snippet lead()}
    Listeners react to publishes: a <strong>Discord channel</strong> gets a release post, a <strong>webhook</strong> gets
    every event signed with its secret. Deliveries are retried with backoff for 24 hours.
  {/snippet}
  {#snippet actions()}
    <Button icon="plus" variant="primary" onclick={() => startCreate('discord')}>New Discord listener</Button>
    <Button icon="plus" onclick={() => startCreate('webhook')}>New webhook</Button>
  {/snippet}
</PageHead>

{#if error}<Status>{error}</Status>{/if}

{#if revealed}
  {@const r = revealed}
  <Secret
    secret={r.secret}
    copyLabel="Copy secret"
    copyTitle="Signing secret of {r.name}"
    ondone={() => (revealed = null)}
  >
    Signing secret for <strong>{r.name}</strong>. Copy it now; it is not shown again.
  </Secret>
{/if}

{#snippet basicFields(f: ListenerForm, creating: boolean)}
  <div class="form-grid">
    <Field label="Name">
      {#snippet children({ id })}<input {id} class="input" bind:value={f.name} required maxlength="100" />{/snippet}
    </Field>
    <Field
      label={f.kind === 'discord' ? 'Discord webhook URL' : 'Target URL'}
      help={creating ? undefined : 'Leave empty to keep the current URL; the stored URL is never shown.'}
    >
      {#snippet children({ id, describedby })}
        <input
          {id}
          class="input"
          aria-describedby={describedby}
          bind:value={f.url}
          type="url"
          required={creating}
          placeholder={creating
            ? f.kind === 'discord'
              ? 'https://discord.com/api/webhooks/…'
              : 'https://example.com/hooks/slipway'
            : ''}
          autocomplete="off"
        />
      {/snippet}
    </Field>
    <Field label="Projects">
      {#snippet children({ id })}
        <select {id} class="input" bind:value={f.project}>
          <option value="">All projects</option>
          {#each projects as p (p.name)}
            <option value={p.name}>{p.display_name} ({p.name})</option>
          {/each}
        </select>
      {/snippet}
    </Field>
  </div>
  {#if f.project === ''}
    <div class="stack-sm">
      <label class="check">
        <input type="checkbox" bind:checked={f.includePrivate} />
        Include private projects
      </label>
      <p class="status status-warning">
        <Icon name="triangle-alert" /><strong class="warn">
          Their events reach everyone who sees this channel or endpoint.
        </strong>
      </p>
    </div>
  {/if}

  <fieldset class="group">
    <legend>
      Events <span class="muted">
        {f.kind === 'discord' ? '(none selected: releases only)' : '(none selected: all)'}
      </span>
    </legend>
    <div class="check-grid">
      {#each EVENT_TYPES as t (t)}
        <label class="check">
          <input type="checkbox" checked={f.types.includes(t)} onchange={() => (f.types = toggle(f.types, t))} />
          {t}
        </label>
      {/each}
    </div>
  </fieldset>
  <fieldset class="group">
    <legend>Channels <span class="muted">(none selected: all)</span></legend>
    <div class="row-lg">
      {#each CHANNELS as c (c)}
        <label class="check">
          <input
            type="checkbox"
            checked={f.channels.includes(c)}
            onchange={() => (f.channels = toggle(f.channels, c))}
          />
          <Badge tone={c}>{c}</Badge>
        </label>
      {/each}
    </div>
  </fieldset>
  {#if f.kind === 'webhook'}
    <div class="form-grid">
      <Field label="Signing">
        {#snippet children({ id })}
          <select {id} class="input" bind:value={f.secretMode}>
            {#if creating}
              <option value="generate">Generate a secret (recommended)</option>
            {:else}
              <option value="keep">Keep the current secret</option>
              <option value="rotate">Rotate: generate a new secret</option>
            {/if}
            <option value="none">Unsigned</option>
          </select>
        {/snippet}
      </Field>
    </div>
  {/if}
{/snippet}

{#if form && editingID === null}
  {@const f = form}
  <Dialog open title={f.kind === 'discord' ? 'New Discord listener' : 'New webhook'} onclose={() => (form = null)}>
    <form id="new-listener" class="stack" onsubmit={save}>
      {@render basicFields(f, true)}
      {#if f.kind === 'discord'}
        <p class="field-help">
          The message format, attachment size and link base URL are set with Edit after creating.
        </p>
      {/if}
      {#if formError}<Status>{formError}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (form = null)} disabled={saving}>Cancel</Button>
      <Button icon="check" variant="primary" type="submit" form="new-listener" disabled={saving}>
        {saving ? 'Saving…' : 'Save'}
      </Button>
    {/snippet}
  </Dialog>
{:else if form}
  {@const f = form}
  <Dialog open title="Edit {f.name}" onclose={() => (form = null)}>
    <form id="edit-listener" class="stack" onsubmit={save}>
      {@render basicFields(f, false)}
      {#if f.kind === 'discord'}
        <div class="form-grid">
          <Field label="Attach the jar up to (MiB)">
            {#snippet children({ id })}<input
                {id}
                class="input"
                type="number"
                bind:value={f.attachmentMiB}
                min="0"
                max="500"
                step="0.5"
              />{/snippet}
          </Field>
          <Field label="Public base URL for links (optional)">
            {#snippet children({ id })}<input
                {id}
                class="input"
                bind:value={f.publicBaseURL}
                type="url"
                placeholder="https://slipway.example.com"
              />{/snippet}
          </Field>
        </div>
        <DiscordFormat form={f} bind:format={f.format} />
      {/if}
      <label class="check">
        <input type="checkbox" bind:checked={f.enabled} />
        Enabled
      </label>

      {#if formError}<Status>{formError}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (form = null)} disabled={saving}>Cancel</Button>
      <Button icon="check" variant="primary" type="submit" form="edit-listener" disabled={saving}>
        {saving ? 'Saving…' : 'Save'}
      </Button>
    {/snippet}
  </Dialog>
{/if}

{#if !loaded}
  <Skeleton kind="rows" count={3} label="Loading listeners…" />
{:else if listeners.length === 0 && !error}
  <Empty>
    No listeners yet.
    {#snippet action()}<Button icon="plus" onclick={() => startCreate('discord')}>
        New Discord listener
      </Button>{/snippet}
  </Empty>
{:else if listeners.length > 0}
  <div class="table-wrap">
    <table class="table table-stack">
      <thead>
        <tr>
          <th scope="col">Name</th><th scope="col">Target</th><th scope="col">Receives</th><th scope="col">State</th>
          <th scope="col"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each listeners as l (l.id)}
          <tr class:dim={!l.enabled}>
            <td data-label="Name"><span class="row"><strong>{l.name}</strong> <Tag>{l.kind}</Tag></span></td>
            <td data-label="Target">
              <code>{l.settings.url}</code>
              {#if l.kind === 'webhook'}
                <div class="muted">{l.settings.secret_set ? `signed (${l.settings.secret_hint})` : 'unsigned'}</div>
              {/if}
            </td>
            <td data-label="Receives">{filterSummary(l)}</td>
            <td data-label="State">
              {#if l.enabled}<Badge tone="success" icon="circle-check">enabled</Badge>{:else}<Badge icon="ban">
                  disabled
                </Badge>{/if}
            </td>
            <td class="actions">
              <div class="row">
                <Button icon="history" size="sm" onclick={() => openLog(l)}>Deliveries</Button>
                <Button icon="send" size="sm" onclick={() => sendTest(l)} disabled={busy === `test-${l.id}`}>
                  {busy === `test-${l.id}` ? 'Sending…' : 'Send test'}
                </Button>
                <Button icon="pencil" size="sm" onclick={() => startEdit(l)}>Edit</Button>
                <Menu label="More" icon="ellipsis" triggerClass="btn btn-sm" align="right">
                  {#snippet children(close)}
                    <button
                      type="button"
                      class="menu-item danger"
                      disabled={busy === `delete-${l.id}`}
                      onclick={() => {
                        close();
                        void remove(l);
                      }}
                    >
                      <Icon name="trash-2" />Delete
                    </button>
                  {/snippet}
                </Menu>
              </div>
            </td>
          </tr>
          {#if testResult?.id === l.id}
            {@const a = testResult.attempt}
            <tr class="sub">
              <td colspan="5">
                <span class="status status-{a.outcome === 'ok' ? 'success' : 'error'}" role="status">
                  <Icon name={a.outcome === 'ok' ? 'circle-check' : 'circle-alert'} />
                  <span>Test: <strong class={a.outcome === 'ok' ? 'ok' : 'danger'}>{attemptLabel(a)}</strong></span>
                  {#if a.summary}<span class="muted">{a.summary}</span>{/if}
                </span>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

{#if logFor}
  {@const target = logFor}
  <section class="stack" aria-labelledby="log-heading">
    <div class="section-head">
      <h2 id="log-heading">Deliveries of {target.name}</h2>
      <Button icon="refresh-cw" onclick={() => openLog(target)}>Refresh</Button>
    </div>
    {#if deliveries.length === 0}
      <Empty>No deliveries yet. Events published from now on appear here.</Empty>
    {:else}
      <ul class="list">
        {#each deliveries as d (d.id)}
          <li class="stack-sm">
            <div class="row">
              <Badge tone={statusTone[d.status]} icon={statusIcon[d.status]}>{d.status.replace('_', ' ')}</Badge>
              <strong>{d.event.type} · {d.event.project}{d.event.version ? ` ${d.event.version}` : ''}</strong>
              <span class="muted grow"><Time iso={d.event.occurred_at} /></span>
              {#if canRetry(d)}
                <Button icon="refresh-cw" size="sm" onclick={() => retry(d)} disabled={busy === `retry-${d.id}`}>
                  {d.status === 'failed' ? 'Retry' : 'Retry now'}
                </Button>
              {/if}
            </div>
            {#if d.status === 'pending' && d.next_attempt_at && d.attempts > 0}
              <div class="muted">Next attempt <Time iso={d.next_attempt_at} mode="until" /></div>
            {/if}
            {#if d.last_error && d.status !== 'succeeded'}
              <div class="status status-error"><Icon name="circle-alert" /><span>{d.last_error}</span></div>
            {/if}
            {#if d.recent_attempts.length > 0}
              <ol class="attempts" aria-label="Attempts, newest first">
                {#each d.recent_attempts as a, i (i)}
                  <li>
                    <strong class={a.outcome === 'ok' ? 'ok' : 'danger'}>{attemptLabel(a)}</strong>
                    <span class="muted"><Time iso={a.at} /></span>
                    {#if a.summary}<span>{a.summary}</span>{/if}
                  </li>
                {/each}
              </ol>
            {/if}
          </li>
        {/each}
      </ul>
      {#if logCursor}<Pager what="deliveries" onclick={() => openLog(target, true)} />{/if}
    {/if}
  </section>
{/if}

<style>
  .attempts {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
    padding-left: var(--space-5);
    font-size: var(--text-sm);
  }
  .attempts li > * + * {
    margin-left: var(--space-2);
  }
</style>
