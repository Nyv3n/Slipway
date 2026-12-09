// Usage statistics (FR-101; optional module): types, formatting and chart geometry (pure, unit-tested).

export interface Usage {
  requests: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  cost_usd: number;
}

export interface NamedUsage extends Usage {
  key: string;
}

export interface ReleaseUsage extends Usage {
  project: string;
  version: string;
  published_at: string;
  agent: string;
  matched: boolean;
  started_at: string;
  ended_at: string;
}

export interface ToolStats {
  tool: string;
  calls: number;
  errors: number;
  avg_ms: number;
  request_bytes: number;
  response_bytes: number;
}

export interface StatsView {
  since: string;
  ingest: { token_set: boolean; last_event_at: string | null };
  totals: Usage;
  days: NamedUsage[];
  models: NamedUsage[];
  releases: ReleaseUsage[];
  release_cost_share: number;
  tools: ToolStats[];
}

export interface IngestToken {
  token: string;
  settings: Record<string, string>;
}

export const PERIODS = [7, 30, 90, 365] as const;

export function statsPath(days: number): string {
  return `/stats?days=${days}`;
}

export function totalTokens(u: Usage): number {
  return u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_creation_tokens;
}

/** formatTokens shortens counts: 950, 12.3k, 4.56M, 1.2B. */
export function formatTokens(n: number): string {
  const units: [number, string][] = [
    [1e9, 'B'],
    [1e6, 'M'],
    [1e3, 'k'],
  ];
  for (const [v, s] of units) {
    if (Math.abs(n) >= v) {
      const x = n / v;
      return `${x >= 100 ? x.toFixed(0) : x >= 10 ? x.toFixed(1) : x.toFixed(2)}${s}`;
    }
  }
  return String(Math.round(n));
}

/** formatUSD shows cents, or three significant digits below one cent. */
export function formatUSD(n: number): string {
  if (n === 0) return '$0';
  if (Math.abs(n) < 0.01) return `$${n.toPrecision(2)}`;
  return `$${n.toFixed(2)}`;
}

export function formatPercent(share: number): string {
  if (share === 0) return '0%';
  if (share < 0.001) return '<0.1%';
  return `${(share * 100).toFixed(share < 0.1 ? 1 : 0)}%`;
}

/** formatDuration shows a window length: 45 s, 12 min, 1 h 5 min. */
export function formatDuration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min`;
  return `${Math.floor(m / 60)} h ${m % 60} min`;
}

/** niceTicks returns 0 and 3-5 round steps covering max (at least one step when max is 0). */
export function niceTicks(max: number): number[] {
  if (!(max > 0)) return [0, 1];
  const raw = max / 4;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = ([1, 2, 2.5, 5, 10].map((f) => f * mag).find((s) => s >= raw) ?? 10 * mag) as number;
  const ticks: number[] = [];
  for (let v = 0; v < max + step * 1e-9; v += step) ticks.push(Number(v.toPrecision(12)));
  if ((ticks.at(-1) ?? 0) < max) ticks.push(Number((ticks.length * step).toPrecision(12)));
  return ticks;
}

/** columnPath draws a column from the baseline with a rounded data end (radius ≤ 4) and a square base. */
export function columnPath(x: number, base: number, width: number, height: number): string {
  if (height <= 0 || width <= 0) return '';
  const r = Math.min(4, width / 2, height);
  const top = base - height;
  return (
    `M${x},${base}V${top + r}Q${x},${top} ${x + r},${top}` +
    `H${x + width - r}Q${x + width},${top} ${x + width},${top + r}V${base}Z`
  );
}

/** settingsSnippet is the block to merge into ~/.claude/settings.json. */
export function settingsSnippet(settings: Record<string, string>): string {
  return JSON.stringify({ env: settings }, null, 2);
}

/** shortDay formats "2026-12-09" as "Dec 9". */
export function shortDay(day: string): string {
  const d = new Date(`${day}T00:00:00Z`);
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' });
}
