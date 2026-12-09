<script lang="ts">
  // Estimated cost per day: one series of columns with a hover/focus tooltip and a table view.
  import { columnPath, formatTokens, formatUSD, niceTicks, shortDay, totalTokens, type NamedUsage } from '../lib/stats';

  let { days }: { days: NamedUsage[] } = $props();

  const W = 720;
  const H = 200;
  const pad = { top: 12, right: 8, bottom: 24, left: 52 };
  const plotW = W - pad.left - pad.right;
  const plotH = H - pad.top - pad.bottom;
  const base = pad.top + plotH;

  let active = $state<number | null>(null);
  let showTable = $state(false);

  const ticks = $derived(niceTicks(Math.max(0, ...days.map((d) => d.cost_usd))));
  const top = $derived(ticks.at(-1) ?? 1);
  const band = $derived(plotW / Math.max(1, days.length));
  const barW = $derived(Math.max(1, Math.min(24, band - 2)));
  const y = (v: number) => base - (v / top) * plotH;
  // Selective x labels: first, middle and last day.
  const labelled = $derived(new Set([0, Math.floor((days.length - 1) / 2), days.length - 1]));
  const tip = $derived(active === null ? null : days[active]);
</script>

<figure class="chart">
  <figcaption>
    <span>Estimated cost per day</span>
    <button class="link" onclick={() => (showTable = !showTable)}>{showTable ? 'Show chart' : 'Show table'}</button>
  </figcaption>
  {#if showTable}
    <table>
      <thead
        ><tr
          ><th>Day</th><th>Requests</th><th>Input</th><th>Output</th><th>Cache read</th><th>Cache write</th><th>Est. cost</th></tr
        ></thead
      >
      <tbody>
        {#each days as d (d.key)}
          <tr>
            <td>{d.key}</td><td>{d.requests}</td><td>{formatTokens(d.input_tokens)}</td><td>{formatTokens(d.output_tokens)}</td>
            <td>{formatTokens(d.cache_read_tokens)}</td><td>{formatTokens(d.cache_creation_tokens)}</td><td>{formatUSD(d.cost_usd)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {:else}
    <div class="plot">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-label="Estimated cost per day">
        {#each ticks as t (t)}
          <line class="grid" x1={pad.left} x2={W - pad.right} y1={y(t)} y2={y(t)} />
          <text class="axis" x={pad.left - 6} y={y(t)} dy="0.32em" text-anchor="end">{formatUSD(t)}</text>
        {/each}
        {#each days as d, i (d.key)}
          {@const x = pad.left + i * band + (band - barW) / 2}
          <path class="col" class:dim={active !== null && active !== i} d={columnPath(x, base, barW, base - y(d.cost_usd))} />
          {#if labelled.has(i)}
            <text class="axis" x={pad.left + i * band + band / 2} y={H - 6} text-anchor="middle">{shortDay(d.key)}</text>
          {/if}
          <!-- Hit target: the whole slot, bigger than the mark. -->
          <rect
            class="hit"
            x={pad.left + i * band}
            y={pad.top}
            width={band}
            height={plotH}
            tabindex="0"
            role="button"
            aria-label={`${d.key}: ${formatUSD(d.cost_usd)}, ${d.requests} requests, ${formatTokens(totalTokens(d))} tokens`}
            onmouseenter={() => (active = i)}
            onmouseleave={() => (active = null)}
            onfocus={() => (active = i)}
            onblur={() => (active = null)}
          />
        {/each}
      </svg>
      {#if tip && active !== null}
        <div
          class="tip"
          role="status"
          style:left={`${Math.min(85, Math.max(15, ((pad.left + (active + 0.5) * band) / W) * 100))}%`}
        >
          <strong>{tip.key}</strong>
          <span>{formatUSD(tip.cost_usd)} estimated · {tip.requests} requests</span>
          <span>input {formatTokens(tip.input_tokens)} · output {formatTokens(tip.output_tokens)}</span>
          <span>cache read {formatTokens(tip.cache_read_tokens)} · write {formatTokens(tip.cache_creation_tokens)}</span>
        </div>
      {/if}
    </div>
  {/if}
</figure>

<style>
  .chart {
    margin: 1rem 0;
    --series-1: #257de0;
  }
  @media (prefers-color-scheme: dark) {
    .chart {
      --series-1: #338ced;
    }
  }
  figcaption {
    display: flex;
    justify-content: space-between;
    font-weight: 600;
    margin-bottom: 0.25rem;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
    font-weight: normal;
  }
  .plot {
    position: relative;
  }
  svg {
    width: 100%;
    height: auto;
    display: block;
  }
  .grid {
    stroke: var(--border);
    stroke-width: 1;
  }
  .axis {
    fill: var(--muted);
    font-size: 11px;
  }
  .col {
    fill: var(--series-1);
  }
  .col.dim {
    opacity: 0.45;
  }
  .hit {
    fill: transparent;
    outline: none;
  }
  .hit:focus-visible {
    stroke: var(--fg);
    stroke-width: 1;
  }
  .tip {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    display: grid;
    gap: 0.1rem;
    padding: 0.4rem 0.6rem;
    font-size: 0.8rem;
    white-space: nowrap;
    background: var(--bg);
    color: var(--fg);
    border: 1px solid var(--border);
    border-radius: 6px;
    pointer-events: none;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.85rem;
  }
  th,
  td {
    text-align: right;
    padding: 0.2rem 0.4rem;
    border-bottom: 1px solid var(--border);
  }
  th:first-child,
  td:first-child {
    text-align: left;
  }
</style>
