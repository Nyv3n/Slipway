<script lang="ts">
  import { ApiError } from '../lib/api/client';
  import {
    guidePath,
    parseUnifiedDiff,
    revisionPath,
    revisionsPath,
    scopeOf,
    updatePath,
    type GuideRevision,
    type GuideView,
    type Page,
    type Scope,
  } from '../lib/guide';
  import { canMaintain } from '../lib/account';
  import { api, session } from '../lib/session.svelte';

  type ProjectItem = { name: string; display_name: string };

  let projects = $state<ProjectItem[]>([]);
  let project = $state(''); // '' = default + global only
  let guide = $state<GuideView | null>(null);
  let loadError = $state('');

  // The scope whose rules, history and editor are shown.
  let scope = $state<Scope>('global');
  let history = $state<GuideRevision[]>([]);
  let nextCursor = $state<string | null>(null);
  let selected = $state<GuideRevision | null>(null);

  let editing = $state(false);
  let draft = $state('');
  let note = $state('');
  let saving = $state(false);
  let saveError = $state('');
  let stale = $state(false);

  const headRev = $derived(scope === 'global' ? (guide?.global_rev ?? 0) : (guide?.project_rev ?? 0));
  const headText = $derived(scope === 'global' ? (guide?.global_rules ?? '') : (guide?.project_rules ?? ''));
  const scopeLabel = $derived(scope === 'global' ? 'Global rules (all projects)' : `Project rules (${project})`);

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function loadProjects() {
    try {
      projects = (await api.get<Page<ProjectItem>>('/projects')).items;
    } catch (e) {
      loadError = message(e);
    }
  }

  async function loadGuide() {
    loadError = '';
    try {
      guide = await api.get<GuideView>(guidePath(project));
    } catch (e) {
      guide = null;
      loadError = message(e);
    }
  }

  async function loadHistory(more = false) {
    try {
      const page = await api.get<Page<GuideRevision>>(revisionsPath(scope, more ? nextCursor : null));
      history = more ? [...history, ...page.items] : page.items;
      nextCursor = page.next_cursor;
    } catch (e) {
      loadError = message(e);
    }
  }

  async function selectRevision(rev: number) {
    try {
      selected = await api.get<GuideRevision>(revisionPath(scope, rev));
    } catch (e) {
      loadError = message(e);
    }
  }

  function chooseScope(s: Scope) {
    scope = s;
    selected = null;
    editing = false;
    void loadHistory();
  }

  function chooseProject(p: string) {
    project = p;
    selected = null;
    editing = false;
    scope = scopeOf(p);
    void loadGuide();
    void loadHistory();
  }

  function startEdit() {
    draft = headText;
    note = '';
    saveError = '';
    stale = false;
    editing = true;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    saving = true;
    saveError = '';
    stale = false;
    try {
      await api.put<GuideRevision>(updatePath(scope), { base_rev: headRev, text: draft, note });
      editing = false;
      await Promise.all([loadGuide(), loadHistory()]);
    } catch (e) {
      if (e instanceof ApiError && e.problem?.type?.endsWith('/stale-revision')) stale = true;
      saveError = message(e);
    } finally {
      saving = false;
    }
  }

  // Reload the head after a conflict; the draft is kept so the user can merge their change.
  async function reloadHead() {
    await Promise.all([loadGuide(), loadHistory()]);
    stale = false;
    saveError = '';
  }

  function when(iso: string): string {
    return new Date(iso).toLocaleString();
  }

  void loadProjects();
  void loadGuide();
  void loadHistory();
</script>

<h1>Changelog guide</h1>
<p class="lead">
  Agents follow this guide when they write changelogs: the built-in default, then your global rules, then the rules of
  the project. Later layers win where rules conflict.
</p>

<label class="picker">
  Project
  <select value={project} onchange={(e) => chooseProject(e.currentTarget.value)}>
    <option value="">— none (default and global rules) —</option>
    {#each projects as p (p.name)}
      <option value={p.name}>{p.display_name} ({p.name})</option>
    {/each}
  </select>
</label>

{#if loadError}<p class="error" role="alert">{loadError}</p>{/if}

<div class="layout">
  <section aria-labelledby="merged-heading">
    <h2 id="merged-heading">Merged guide</h2>
    {#if guide}
      <pre class="markdown">{guide.text}</pre>
    {:else if !loadError}
      <p class="muted">Loading…</p>
    {/if}
  </section>

  <section aria-labelledby="rules-heading">
    <div class="tabs" role="tablist" aria-label="Rule set">
      <button role="tab" aria-selected={scope === 'global'} onclick={() => chooseScope('global')}>Global</button>
      {#if project}
        <button role="tab" aria-selected={scope !== 'global'} onclick={() => chooseScope(scopeOf(project))}>
          Project {project}
        </button>
      {/if}
    </div>

    <h2 id="rules-heading">{scopeLabel} <span class="muted">revision {headRev}</span></h2>

    {#if editing}
      <form onsubmit={save}>
        <label>
          Rules (Markdown, replaces the current text; empty clears the rules)
          <textarea bind:value={draft} rows="14" maxlength="32768" spellcheck="true"></textarea>
        </label>
        <label>
          Note (optional)
          <input bind:value={note} maxlength="200" placeholder="What changed and why" />
        </label>
        {#if saveError}
          <p class="error" role="alert">
            {saveError}
            {#if stale}<button type="button" onclick={reloadHead}>Load the newer revision</button>{/if}
          </p>
        {/if}
        <div class="actions">
          <button type="button" onclick={() => (editing = false)} disabled={saving}>Cancel</button>
          <button type="submit" disabled={saving}>{saving ? 'Saving…' : `Save as revision ${headRev + 1}`}</button>
        </div>
      </form>
    {:else}
      {#if headText}
        <pre class="markdown">{headText}</pre>
      {:else}
        <p class="muted">No rules set.</p>
      {/if}
      {#if guide && (scope === 'global' ? session.admin : canMaintain(session.me, project))}
        <button onclick={startEdit}>Edit rules</button>
      {/if}
    {/if}

    <h3>History</h3>
    {#if history.length === 0}
      <p class="muted">No revisions yet.</p>
    {:else}
      <ol class="history">
        {#each history as r (r.rev)}
          <li>
            <button class="link" aria-current={selected?.rev === r.rev ? 'true' : undefined} onclick={() => selectRevision(r.rev)}>
              Revision {r.rev}
            </button>
            <span class="muted">{when(r.created_at)} · {r.author}</span>
            {#if r.note}<span class="note">{r.note}</span>{/if}
          </li>
        {/each}
      </ol>
      {#if nextCursor}<button onclick={() => loadHistory(true)}>Older revisions</button>{/if}
    {/if}

    {#if selected}
      <h3>Revision {selected.rev} <span class="muted">changes since revision {selected.diff_from}</span></h3>
      {#if selected.diff}
        <pre class="diff">{#each parseUnifiedDiff(selected.diff) as line, i (i)}<span class={line.kind}>{line.text}</span>{/each}</pre>
      {:else}
        <p class="muted">No changes.</p>
      {/if}
    {/if}
  </section>
</div>

<style>
  .lead,
  .muted {
    color: var(--muted);
  }
  .picker {
    display: inline-flex;
    gap: 0.5rem;
    align-items: center;
    margin-bottom: 1rem;
  }
  .layout {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(22rem, 1fr));
    gap: 2rem;
  }
  h2 {
    font-size: 1.15rem;
  }
  h3 {
    font-size: 1rem;
    margin-top: 1.5rem;
  }
  pre {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    padding: 0.75rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 0.85rem;
    max-height: 32rem;
    overflow: auto;
  }
  .tabs {
    display: flex;
    gap: 0.25rem;
    border-bottom: 1px solid var(--border);
  }
  .tabs button {
    border: none;
    background: none;
    color: inherit;
    padding: 0.4rem 0.8rem;
    cursor: pointer;
  }
  .tabs button[aria-selected='true'] {
    border-bottom: 2px solid var(--accent);
    font-weight: 600;
  }
  form {
    display: grid;
    gap: 0.75rem;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  textarea,
  input {
    font: inherit;
    padding: 0.4rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  textarea {
    font-family: ui-monospace, monospace;
    font-size: 0.85rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
  }
  .error {
    color: var(--danger);
  }
  .history {
    padding-left: 1.25rem;
  }
  .history li {
    margin-bottom: 0.25rem;
  }
  .note {
    display: block;
  }
  .link {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent);
    text-decoration: underline;
    cursor: pointer;
    font: inherit;
  }
  .link[aria-current='true'] {
    font-weight: 600;
  }
  .diff span {
    display: block;
  }
  .diff .add {
    color: var(--success);
    background: color-mix(in srgb, var(--success) 12%, transparent);
  }
  .diff .del {
    color: var(--danger);
    background: color-mix(in srgb, var(--danger) 12%, transparent);
  }
  .diff .hunk,
  .diff .file {
    color: var(--muted);
  }
</style>
