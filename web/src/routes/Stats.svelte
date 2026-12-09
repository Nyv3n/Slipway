<script lang="ts">
  // Usage statistics (FR-101; optional module): setup, period, totals, daily cost, models, releases, tools.
  import { untrack } from 'svelte';
  import CostChart from '../components/CostChart.svelte';
  import { href } from '../lib/router';
  import { relativeTime } from '../lib/browse';
  import {
    formatDuration,
    formatPercent,
    formatTokens,
    formatUSD,
    PERIODS,
    settingsSnippet,
    statsPath,
    totalTokens,
    type IngestToken,
    type StatsView,
  } from '../lib/stats';
  import { ApiError } from '../lib/api/client';
  import { api } from '../lib/session.svelte';

  let days = $state(30);
  let view = $state<StatsView | null>(null);
  let error = $state('');
  let disabled = $state(false);
  let created = $state<IngestToken | null>(null);
  let copied = $state(false);

  $effect(() => {
    const d = days;
    untrack(() => void load(d));
  });

  async function load(d: number) {
    try {
      view = await api.get<StatsView>(statsPath(d));
      error = '';
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) disabled = true;
      else error = e instanceof Error ? e.message : String(e);
    }
  }

  async function createToken() {
    if (view?.ingest.token_set && !confirm('Replace the ingest token? Claude Code must then use the new one.')) return;
    try {
      created = await api.post<IngestToken>('/stats/ingest-token', {});
      copied = false;
      await load(days);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function copy() {
    if (!created) return;
    await navigator.clipboard.writeText(settingsSnippet(created.settings));
    copied = true;
  }

  const releases = $derived(view?.releases ?? []);
  const matched = $derived(releases.filter((r) => r.matched));
  const releaseCost = $derived(matched.reduce((s, r) => s + r.cost_usd, 0));
</script>

<h1>Usage statistics</h1>

{#if disabled}
  <p>
    The statistics module is off. Start the publisher with <code>PUBLISHER_STATS=on</code> (for Docker:
    <code>-e PUBLISHER_STATS=on</code>) to collect token usage from Claude Code.
  </p>
{:else}
  <p class="muted">
    Token usage from Claude Code's telemetry. Costs are Claude Code's estimates at API prices; on a subscription you are not
    billed per token, so read them as a comparison.
  </p>
  {#if error}<p class="error" role="alert">{error}</p>{/if}

  {#if view}
    <section class="setup" aria-labelledby="setup-heading">
      <h2 id="setup-heading">Connection</h2>
      {#if created}
        <p>
          Merge this into <code>~/.claude/settings.json</code> (user settings; Claude Code ignores these variables in a
          project's settings) and restart Claude Code. The token is shown only now; it can only send statistics.
        </p>
        <pre>{settingsSnippet(created.settings)}</pre>
        <button onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
      {:else if view.ingest.token_set}
        <p>
          {#if view.ingest.last_event_at}
            Receiving telemetry · last data {relativeTime(view.ingest.last_event_at)}.
          {:else}
            Waiting for the first telemetry from Claude Code.
          {/if}
          <button class="link" onclick={createToken}>Replace token</button>
        </p>
      {:else}
        <p>Create an ingest token; you get the Claude Code settings to paste. Only numbers are stored, never prompts or code.</p>
        <button onclick={createToken}>Create ingest token</button>
      {/if}
    </section>

    <label class="period">
      Period
      <select bind:value={days}>
        {#each PERIODS as p (p)}<option value={p}>Last {p} days</option>{/each}
      </select>
    </label>

    <div class="tiles">
      <div class="tile"><span class="label">Tokens</span><span class="value">{formatTokens(totalTokens(view.totals))}</span></div>
      <div class="tile"><span class="label">Estimated cost</span><span class="value">{formatUSD(view.totals.cost_usd)}</span></div>
      <div class="tile"><span class="label">Releases measured</span><span class="value">{matched.length}</span></div>
      <div class="tile">
        <span class="label">Per release</span><span class="value"
          >{matched.length ? formatUSD(releaseCost / matched.length) : '–'}</span
        >
      </div>
      <div class="tile">
        <span class="label">Share spent on releases</span><span class="value">{formatPercent(view.release_cost_share)}</span>
      </div>
    </div>

    <CostChart days={view.days} />

    <h2>Releases</h2>
    {#if releases.length === 0}
      <p class="muted">No releases in this period yet. A release is measured a few minutes after it is published.</p>
    {:else}
      <table>
        <thead
          ><tr><th>Version</th><th>Published</th><th>By</th><th>Duration</th><th>Requests</th><th>Tokens</th><th>Est. cost</th></tr
          ></thead
        >
        <tbody>
          {#each releases as r (r.project + r.version)}
            <tr>
              <td><a href={href('projects', r.project, 'versions', r.version)}>{r.project} {r.version}</a></td>
              <td>{relativeTime(r.published_at)}</td>
              <td>{r.agent || '–'}</td>
              {#if r.matched}
                <td>{formatDuration(Date.parse(r.ended_at) - Date.parse(r.started_at))}</td>
                <td>{r.requests}</td>
                <td>{formatTokens(totalTokens(r))}</td>
                <td>{formatUSD(r.cost_usd)}</td>
              {:else}
                <td colspan="4" class="muted">no telemetry for this release</td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}

    <h2>Models</h2>
    {#if view.models.length === 0}
      <p class="muted">No requests in this period.</p>
    {:else}
      <table>
        <thead
          ><tr><th>Model</th><th>Requests</th><th>Input</th><th>Output</th><th>Cache read</th><th>Cache write</th><th>Est. cost</th></tr
          ></thead
        >
        <tbody>
          {#each view.models as m (m.key)}
            <tr>
              <td>{m.key || 'unknown'}</td><td>{m.requests}</td><td>{formatTokens(m.input_tokens)}</td>
              <td>{formatTokens(m.output_tokens)}</td><td>{formatTokens(m.cache_read_tokens)}</td>
              <td>{formatTokens(m.cache_creation_tokens)}</td><td>{formatUSD(m.cost_usd)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}

    <h2>Publisher tools</h2>
    {#if view.tools.length === 0}
      <p class="muted">No tool calls in this period.</p>
    {:else}
      <table>
        <thead><tr><th>Tool</th><th>Calls</th><th>Errors</th><th>Avg. time</th><th>Sent</th><th>Returned</th></tr></thead>
        <tbody>
          {#each view.tools as t (t.tool)}
            <tr>
              <td><code>{t.tool}</code></td><td>{t.calls}</td><td>{t.errors}</td><td>{Math.round(t.avg_ms)} ms</td>
              <td>{formatTokens(t.request_bytes)}B</td><td>{formatTokens(t.response_bytes)}B</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {:else if !error}
    <p class="muted">Loading…</p>
  {/if}
{/if}

<style>
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
  .setup {
    padding: 0.75rem 1rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    margin-bottom: 1rem;
  }
  .setup h2 {
    margin: 0 0 0.5rem;
    font-size: 1.1rem;
  }
  pre {
    overflow-x: auto;
    padding: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 0.8rem;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
  }
  .period {
    display: inline-flex;
    gap: 0.5rem;
    align-items: center;
  }
  select {
    font: inherit;
    padding: 0.3rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(9rem, 1fr));
    gap: 0.75rem;
    margin: 1rem 0;
  }
  .tile {
    display: grid;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .label {
    color: var(--muted);
    font-size: 0.85rem;
  }
  .value {
    font-size: 1.5rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.9rem;
    font-variant-numeric: tabular-nums;
  }
  th,
  td {
    text-align: right;
    padding: 0.25rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  th:first-child,
  td:first-child {
    text-align: left;
  }
</style>
