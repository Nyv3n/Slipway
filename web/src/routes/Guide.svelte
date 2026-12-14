<script lang="ts">
  import { Button, Empty, Field, PageHead, Pager, Skeleton, Status, Tabs, Tag } from '@webmcp-kit/ui';
  import { ApiError } from '@webmcp-kit/ui/lib/api';
  import { actorLabel } from '../lib/browse';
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
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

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
      toast(`Saved as revision ${headRev + 1}.`);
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

<PageHead title="Changelog guide">
  {#snippet lead()}
    Agents follow this guide when they write changelogs: the built-in default, then your global rules, then the rules of
    the project. <strong>Later layers win</strong> where rules conflict.
  {/snippet}
</PageHead>

<div class="picker">
  <Field label="Project" help="Choosing a project shows its rules and the guide its agents get.">
    {#snippet children({ id, describedby })}
      <select
        {id}
        class="input"
        aria-describedby={describedby}
        value={project}
        onchange={(e) => chooseProject(e.currentTarget.value)}
      >
        <option value="">— none (default and global rules) —</option>
        {#each projects as p (p.name)}
          <option value={p.name}>{p.display_name} ({p.name})</option>
        {/each}
      </select>
    {/snippet}
  </Field>
</div>

{#if loadError}<Status>{loadError}</Status>{/if}

<div class="cols-2">
  <section class="stack" aria-labelledby="rules-heading">
    <Tabs
      label="Rule set"
      selected={scope === 'global' ? 'global' : 'project'}
      onselect={(id) => chooseScope(id === 'global' ? 'global' : scopeOf(project))}
      items={[
        { id: 'global', label: 'Global', icon: 'boxes' },
        ...(project ? [{ id: 'project', label: `Project ${project}`, icon: 'tag' as const }] : []),
      ]}
    />

    <div class="section-head">
      <h2 id="rules-heading">{scopeLabel}</h2>
      <Tag>revision {headRev}</Tag>
    </div>

    {#if editing}
      <form class="stack" onsubmit={save}>
        <Field label="Rules" help="Markdown. Replaces the current text; empty clears the rules.">
          {#snippet children({ id, describedby })}
            <textarea
              {id}
              class="input mono"
              aria-describedby={describedby}
              bind:value={draft}
              rows="14"
              maxlength="32768"
              spellcheck="true"></textarea>
          {/snippet}
        </Field>
        <Field label="Note (optional)">
          {#snippet children({ id })}<input
              {id}
              class="input"
              bind:value={note}
              maxlength="200"
              placeholder="What changed and why"
            />{/snippet}
        </Field>
        {#if saveError}
          <Status>{saveError}</Status>
          {#if stale}
            <div class="row"><Button icon="refresh-cw" onclick={reloadHead}>Load the newer revision</Button></div>
            <p class="field-help">
              Your draft stays in the editor, so you can merge it with the newer text and save again.
            </p>
          {/if}
        {/if}
        <div class="form-actions">
          <Button icon="x" onclick={() => (editing = false)} disabled={saving}>Cancel</Button>
          <Button icon="check" variant="primary" type="submit" disabled={saving}>
            {saving ? 'Saving…' : `Save as revision ${headRev + 1}`}
          </Button>
        </div>
      </form>
    {:else}
      {#if headText}
        <pre class="markdown">{headText}</pre>
      {:else if guide}
        <Empty>No rules set.</Empty>
      {/if}
      {#if guide && (scope === 'global' ? session.admin : canMaintain(session.me, project))}
        <div class="row"><Button icon="pencil" onclick={startEdit}>Edit rules</Button></div>
      {/if}
    {/if}

    <h3>History</h3>
    {#if history.length === 0}
      <Empty>No revisions yet.</Empty>
    {:else}
      <ol class="list">
        {#each history as r (r.rev)}
          <li class="row">
            <Button
              variant="link"
              icon="history"
              aria-current={selected?.rev === r.rev ? 'true' : undefined}
              onclick={() => selectRevision(r.rev)}
            >
              Revision {r.rev}
            </Button>
            <span class="muted">{when(r.created_at)} · <span title={r.author}>{actorLabel(r.author)}</span></span>
            {#if r.note}<span>{r.note}</span>{/if}
          </li>
        {/each}
      </ol>
      {#if nextCursor}<Pager what="revisions" onclick={() => loadHistory(true)} />{/if}
    {/if}

    {#if selected}
      <h3>Revision {selected.rev} <span class="muted">changes since revision {selected.diff_from}</span></h3>
      {#if selected.diff}
        <pre class="diff">{#each parseUnifiedDiff(selected.diff) as line, i (i)}<span class={line.kind}
              >{line.text}</span
            >{/each}</pre>
      {:else}
        <Empty>No changes.</Empty>
      {/if}
    {/if}
  </section>

  <section class="stack" aria-labelledby="merged-heading">
    <h2 id="merged-heading">Merged guide</h2>
    <p class="muted">
      What agents receive{project ? ` for ${project}` : ''}: default, global and project rules together.
    </p>
    {#if guide}
      <pre class="markdown">{guide.text}</pre>
    {:else if !loadError}
      <Skeleton kind="text" count={8} label="Loading the guide…" />
    {/if}
  </section>
</div>

<style>
  .picker {
    max-width: 28rem;
  }
  h3 .muted {
    font-weight: 400;
    font-size: var(--text-md);
  }
</style>
