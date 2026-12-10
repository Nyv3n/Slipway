<script lang="ts">
  import CopyButton from '../components/CopyButton.svelte';
  import DiscordFormat from '../components/DiscordFormat.svelte';
  import { relativeTime } from '../lib/browse';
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
      await load();
    } catch (e) {
      formError = message(e);
    } finally {
      saving = false;
    }
  }

  async function remove(l: ListenerView) {
    if (!confirm(`Delete listener "${l.name}" and its delivery log?`)) return;
    busy = `delete-${l.id}`;
    try {
      await api.del(listenerPath(l.id));
      if (logFor?.id === l.id) logFor = null;
      await load();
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
    } catch (e) {
      error = message(e);
    } finally {
      busy = '';
    }
  }

  function when(iso: string): string {
    return new Date(iso).toLocaleString();
  }

  void load();
</script>

<h1>Listeners</h1>
<p class="lead">
  Listeners react to publishes: a Discord channel gets a release post, a webhook gets every event signed with its
  secret. Deliveries are retried with backoff for 24 hours.
</p>

<div class="toolbar">
  <button onclick={() => startCreate('discord')}>New Discord listener</button>
  <button onclick={() => startCreate('webhook')}>New webhook</button>
</div>

{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if revealed}
  <div class="secret" role="status">
    <p>
      Signing secret for <strong>{revealed.name}</strong>. Copy it now; it is not shown again.
    </p>
    <code>{revealed.secret}</code>
    <CopyButton text={revealed.secret} label="Copy secret" title="Signing secret of {revealed.name}" />
    <button class="link" onclick={() => (revealed = null)}>Done</button>
  </div>
{/if}

{#if form}
  <form class="editor" onsubmit={save} aria-label={editingID === null ? 'New listener' : 'Edit listener'}>
    <h2>{editingID === null ? `New ${form.kind === 'discord' ? 'Discord listener' : 'webhook'}` : `Edit ${form.name}`}</h2>
    <label>
      Name
      <input bind:value={form.name} required maxlength="100" />
    </label>
    <label>
      {form.kind === 'discord' ? 'Discord webhook URL' : 'Target URL'}
      <input
        bind:value={form.url}
        type="url"
        required={editingID === null}
        placeholder={editingID === null
          ? form.kind === 'discord'
            ? 'https://discord.com/api/webhooks/…'
            : 'https://example.com/hooks/publisher'
          : 'Leave empty to keep the current URL'}
        autocomplete="off"
      />
    </label>
    <label>
      Projects
      <select bind:value={form.project}>
        <option value="">All projects</option>
        {#each projects as p (p.name)}
          <option value={p.name}>{p.display_name} ({p.name})</option>
        {/each}
      </select>
    </label>
    {#if form.project === ''}
      <label class="check">
        <input type="checkbox" bind:checked={form.includePrivate} />
        Include private projects (their events reach everyone who sees this channel or endpoint)
      </label>
    {/if}

    <fieldset>
      <legend>Events {form.kind === 'discord' ? '(none selected: releases only)' : '(none selected: all)'}</legend>
      {#each EVENT_TYPES as t (t)}
        <label class="check">
          <input type="checkbox" checked={form.types.includes(t)} onchange={() => form && (form.types = toggle(form.types, t))} />
          {t}
        </label>
      {/each}
    </fieldset>
    <fieldset>
      <legend>Channels (none selected: all)</legend>
      {#each CHANNELS as c (c)}
        <label class="check">
          <input type="checkbox" checked={form.channels.includes(c)} onchange={() => form && (form.channels = toggle(form.channels, c))} />
          <span class="chan {c}">{c}</span>
        </label>
      {/each}
    </fieldset>

    {#if form.kind === 'webhook'}
      <label>
        Signing
        <select bind:value={form.secretMode}>
          {#if editingID === null}
            <option value="generate">Generate a secret (recommended)</option>
          {:else}
            <option value="keep">Keep the current secret</option>
            <option value="rotate">Rotate: generate a new secret</option>
          {/if}
          <option value="none">Unsigned</option>
        </select>
      </label>
    {:else}
      <label>
        Attach the jar up to (MiB)
        <input type="number" bind:value={form.attachmentMiB} min="0" max="500" step="0.5" />
      </label>
      <label>
        Public base URL for links (optional)
        <input bind:value={form.publicBaseURL} type="url" placeholder="https://publisher.example.com" />
      </label>
      <DiscordFormat {form} bind:format={form.format} />
    {/if}
    <label class="check">
      <input type="checkbox" bind:checked={form.enabled} />
      Enabled
    </label>

    {#if formError}<p class="error" role="alert">{formError}</p>{/if}
    <div class="actions">
      <button type="button" onclick={() => (form = null)} disabled={saving}>Cancel</button>
      <button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</button>
    </div>
  </form>
{/if}

{#if loaded && listeners.length === 0 && !error}
  <p class="muted">No listeners yet.</p>
{:else if listeners.length > 0}
  <table>
    <thead>
      <tr><th>Name</th><th>Target</th><th>Receives</th><th>State</th><th><span class="sr-only">Actions</span></th></tr>
    </thead>
    <tbody>
      {#each listeners as l (l.id)}
        <tr>
          <td><strong>{l.name}</strong> <span class="muted">{l.kind}</span></td>
          <td>
            <code>{l.settings.url}</code>
            {#if l.kind === 'webhook'}
              <div class="muted">{l.settings.secret_set ? `signed (${l.settings.secret_hint})` : 'unsigned'}</div>
            {/if}
          </td>
          <td>{filterSummary(l)}</td>
          <td>{l.enabled ? 'enabled' : 'disabled'}</td>
          <td class="row-actions">
            <button onclick={() => openLog(l)}>Deliveries</button>
            <button onclick={() => sendTest(l)} disabled={busy === `test-${l.id}`}>
              {busy === `test-${l.id}` ? 'Sending…' : 'Send test'}
            </button>
            <button onclick={() => startEdit(l)}>Edit</button>
            <button class="danger" onclick={() => remove(l)} disabled={busy === `delete-${l.id}`}>Delete</button>
          </td>
        </tr>
        {#if testResult?.id === l.id}
          <tr class="test">
            <td colspan="5"><span role="status">
              Test: <span class={testResult.attempt.outcome === 'ok' ? 'ok' : 'error'}>{attemptLabel(testResult.attempt)}</span>
              {#if testResult.attempt.summary}<span class="muted">{testResult.attempt.summary}</span>{/if}</span>
            </td>
          </tr>
        {/if}
      {/each}
    </tbody>
  </table>
{/if}

{#if logFor}
  <section aria-labelledby="log-heading">
    <h2 id="log-heading">Deliveries of {logFor.name}</h2>
    {#if deliveries.length === 0}
      <p class="muted">No deliveries yet. Events published from now on appear here.</p>
    {:else}
      <ul class="log">
        {#each deliveries as d (d.id)}
          <li>
            <div class="head">
              <span class="status {d.status}">{d.status.replace('_', ' ')}</span>
              <span>{d.event.type} · {d.event.project}{d.event.version ? ` ${d.event.version}` : ''}</span>
              <span class="muted" title={when(d.event.occurred_at)}>{relativeTime(d.event.occurred_at)}</span>
              {#if canRetry(d)}
                <button onclick={() => retry(d)} disabled={busy === `retry-${d.id}`}>
                  {d.status === 'failed' ? 'Retry' : 'Retry now'}
                </button>
              {/if}
            </div>
            {#if d.status === 'pending' && d.next_attempt_at && d.attempts > 0}
              <div class="muted">Next attempt {when(d.next_attempt_at)}</div>
            {/if}
            {#if d.last_error && d.status !== 'succeeded'}<div class="error">{d.last_error}</div>{/if}
            {#if d.recent_attempts.length > 0}
              <ol class="attempts" aria-label="Attempts, newest first">
                {#each d.recent_attempts as a, i (i)}
                  <li>
                    <span class={a.outcome === 'ok' ? 'ok' : 'error'}>{attemptLabel(a)}</span>
                    <span class="muted">{when(a.at)}</span>
                    {#if a.summary}<span>{a.summary}</span>{/if}
                  </li>
                {/each}
              </ol>
            {/if}
          </li>
        {/each}
      </ul>
      {#if logCursor}<button onclick={() => logFor && openLog(logFor, true)}>Older deliveries</button>{/if}
    {/if}
  </section>
{/if}

<style>
  .lead,
  .muted {
    color: var(--muted);
  }
  .toolbar,
  .actions,
  .row-actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .actions {
    justify-content: flex-end;
  }
  .error {
    color: var(--danger);
  }
  .ok {
    color: var(--success);
  }
  .editor {
    display: grid;
    gap: 0.75rem;
    max-width: 52rem;
    margin: 1rem 0;
    padding: 1rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .editor h2 {
    margin: 0;
    font-size: 1.15rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  label.check {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
  fieldset {
    border: 1px solid var(--border);
    border-radius: 6px;
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 1rem;
  }
  input:not([type='checkbox']),
  select {
    font: inherit;
    padding: 0.4rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    margin-top: 1rem;
  }
  th,
  td {
    text-align: left;
    padding: 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  code {
    overflow-wrap: anywhere;
  }
  .danger {
    color: var(--danger);
  }
  .secret {
    margin: 1rem 0;
    padding: 0.75rem 1rem;
    border: 1px solid var(--warning);
    border-radius: 6px;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: center;
  }
  .secret p {
    flex-basis: 100%;
    margin: 0;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    text-decoration: underline;
    cursor: pointer;
  }
  .log {
    list-style: none;
    padding: 0;
  }
  .log > li {
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--border);
  }
  .head {
    display: flex;
    gap: 0.75rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .status {
    font-size: 0.8rem;
    padding: 0.05rem 0.5rem;
    border-radius: 999px;
    border: 1px solid currentColor;
  }
  .status.succeeded {
    color: var(--success);
  }
  .status.failed {
    color: var(--danger);
  }
  .status.pending,
  .status.in_flight {
    color: var(--warning);
  }
  .attempts {
    margin: 0.25rem 0 0;
    padding-left: 1.25rem;
    font-size: 0.9rem;
  }
  .attempts li span + span {
    margin-left: 0.5rem;
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
  }
</style>
