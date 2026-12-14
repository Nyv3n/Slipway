<script lang="ts">
  // The project list (feature 003): the person's pins first, then every other project they may read,
  // page by page. Search, filters and the order apply by themselves (typed text after a short pause)
  // and live in the address; the next page loads near the end of the list, or with "Show more projects".
  import { Badge, Button, Empty, Field, Icon, PageHead, Skeleton, Status, Tag, Time } from '@webmcp-kit/ui';
  import { hrefQuery, href } from '@webmcp-kit/ui/lib/router';
  import { untrack } from 'svelte';
  import PinToggle from '../components/PinToggle.svelte';
  import { roleIn } from '../lib/account';
  import { coverAngle, highlightParts, prereleases, projectInitials } from '../lib/browse';
  import {
    activeFilters,
    appendNew,
    defaultView,
    isFiltered,
    listPath,
    placeUnpinned,
    sortLabels,
    viewFromQuery,
    viewQuery,
    type ListedProject,
    type ProjectPage,
    type ProjectSort,
    type ProjectView,
  } from '../lib/projects';
  import { api, session } from '../lib/session.svelte';

  let { query }: { query: URLSearchParams } = $props();

  // What the person chose; `applied` is what the list currently shows (search text after the pause).
  let view = $state<ProjectView>(untrack(() => viewFromQuery(query)));
  let applied = $state<ProjectView>(untrack(() => viewFromQuery(query)));
  let pinned = $state<ListedProject[]>([]);
  let rest = $state<ListedProject[]>([]);
  let cursor = $state<string | null>(null);
  let loaded = $state(false);
  let loadingMore = $state(false);
  let error = $state('');
  let announce = $state('');
  // The view the shown list answers (it trails `applied` while a request is in flight).
  let shown = $state<ProjectView>(untrack(() => viewFromQuery(query)));
  // Only the latest request may update the list (a newer view overtakes an answer in flight).
  let latest = 0;

  const shownCount = $derived(pinned.length + rest.length);
  const filtered = $derived(isFiltered(shown));
  const noMatch = $derived.by(() => {
    const filters = activeFilters(shown);
    return (
      'No project matches' +
      (shown.q ? ` “${shown.q}”` : '') +
      (filters.length ? ` with ${filters.join(', ')}` : '') +
      '.'
    );
  });

  async function load() {
    const mine = ++latest;
    error = '';
    try {
      const [pins, first] = await Promise.all([
        api.get<ProjectPage>(listPath(applied, { pinned: 'only' })),
        api.get<ProjectPage>(listPath(applied, { pinned: 'exclude' })),
      ]);
      if (mine !== latest) return;
      shown = applied;
      pinned = pins.items;
      rest = first.items;
      cursor = first.next_cursor;
    } catch (e) {
      if (mine === latest) error = e instanceof Error ? e.message : String(e);
    } finally {
      if (mine === latest) loaded = true;
    }
  }

  async function loadMore() {
    if (!cursor || loadingMore) return;
    const mine = latest;
    loadingMore = true;
    announce = 'Loading more projects…';
    try {
      const next = await api.get<ProjectPage>(listPath(applied, { pinned: 'exclude', cursor }));
      if (mine !== latest) return;
      rest = appendNew(rest, next.items);
      cursor = next.next_cursor;
      announce = `${pinned.length + rest.length} projects shown`;
    } catch (e) {
      if (mine === latest) error = e instanceof Error ? e.message : String(e);
    } finally {
      loadingMore = false;
    }
  }

  /** apply shows the chosen view from its first page and keeps it in the address. */
  function apply() {
    clearTimeout(timer);
    const next = { ...view, q: view.q.trim() };
    if (JSON.stringify(next) === JSON.stringify(applied)) return;
    applied = next;
    cursor = null;
    announce = '';
    history.replaceState(history.state, '', hrefQuery([], viewQuery(next)));
    void load();
  }
  let timer: ReturnType<typeof setTimeout> | undefined;
  function applySoon() {
    clearTimeout(timer);
    timer = setTimeout(apply, 250);
  }
  $effect(() => () => clearTimeout(timer));

  function searchKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && view.q !== '') {
      e.preventDefault();
      view.q = '';
      apply();
    } else if (e.key === 'Enter') {
      e.preventDefault();
      apply();
    }
  }

  /** setPinned moves a card between the Pinned row and the rest after the server accepted it. */
  function setPinned(p: ListedProject, on: boolean) {
    const card = { ...p, pinned: on };
    if (on) {
      rest = rest.filter((x) => x.name !== p.name);
      pinned = [...pinned.filter((x) => x.name !== p.name), card];
    } else {
      pinned = pinned.filter((x) => x.name !== p.name);
      rest = placeUnpinned(rest, card, shown.sort, cursor !== null);
    }
    announce = `${p.display_name} ${on ? 'pinned' : 'unpinned'}.`;
  }

  function clearFilters() {
    view = { ...defaultView, sort: view.sort };
    apply();
  }

  // Back and forward (or a link) change the address: show that view.
  $effect(() => {
    const fromAddress = viewFromQuery(query);
    untrack(() => {
      if (JSON.stringify(fromAddress) === JSON.stringify(applied)) return;
      view = fromAddress;
      applied = fromAddress;
      cursor = null;
      void load();
    });
  });

  void load();

  // Near the end of the list the next page loads by itself; the button below is the fallback.
  let sentinel = $state<HTMLElement | undefined>();
  $effect(() => {
    if (!sentinel || typeof IntersectionObserver === 'undefined') return;
    const io = new IntersectionObserver((entries) => entries.some((x) => x.isIntersecting) && void loadMore(), {
      rootMargin: '0px 0px 600px 0px',
    });
    io.observe(sentinel);
    return () => io.disconnect();
  });
</script>

{#snippet marked(text: string)}{#each highlightParts(text, shown.q) as part, i (i)}{#if part.match}<mark>
        {part.text}
      </mark>{:else}{part.text}{/if}{/each}{/snippet}

{#snippet card(p: ListedProject)}
  {@const role = roleIn(session.me, p.name)}
  <li class="card">
    <div class="card-cover" style:--cover-angle="{coverAngle(p.name)}deg">
      <span class="card-initials" aria-hidden="true">{projectInitials(p.display_name)}</span>
    </div>
    <div class="pin">
      <PinToggle project={p.name} pinned={!!p.pinned} compact onchange={(on) => setPinned(p, on)} />
    </div>
    <div class="card-body">
      <div>
        <h3><a class="card-link name" href={href('projects', p.name)}>{@render marked(p.display_name)}</a></h3>
        <div class="mono muted">{@render marked(p.name)}</div>
      </div>
      {#if p.description}<p class="clamp-2">{@render marked(p.description)}</p>{/if}
      <div class="row latest">
        {#if p.latest_release}
          <Badge
            tone="release"
            icon="tag"
            href={href('projects', p.name, 'versions', p.latest_release.version)}
            title="Latest release"
          >
            <span class="mono">{p.latest_release.version}</span>
          </Badge>
          <span class="muted"><Time iso={p.latest_release.published_at} /></span>
        {:else}
          <span class="muted">No release yet</span>
        {/if}
        {#each prereleases(p) as pre (pre.channel)}
          <Badge
            tone={pre.channel}
            icon="tag"
            href={href('projects', p.name, 'versions', pre.ref.version)}
            title="Latest {pre.channel}"
          >
            <span class="mono">{pre.ref.version}</span>
          </Badge>
        {/each}
      </div>
    </div>
    {#if p.visibility || role}
      <div class="card-footer">
        {#if p.visibility === 'private'}<Tag icon="lock" title="Only members see this project.">Private</Tag>
        {:else if p.visibility === 'internal'}<Tag
            icon="building-2"
            title="Everyone who can sign in sees this project."
          >
            Internal
          </Tag>{/if}
        {#if role}<Tag icon="users" title="Your role in this project">{role}</Tag>{/if}
      </div>
    {/if}
  </li>
{/snippet}

<PageHead title="Projects">
  {#snippet lead()}Pick a project, or go <strong>straight to its newest build</strong> through the version badge.{/snippet}
</PageHead>

{#if error}
  <Status>{error}</Status>
{:else if !loaded}
  <Skeleton kind="cards" count={6} label="Loading projects…" />
{:else if shownCount === 0 && !filtered}
  <Empty>No projects yet. An agent registers one with the <code>handshake</code> tool.</Empty>
{:else}
  <div class="stack">
    <div class="form-inline" role="search" aria-label="Find projects">
      <Field label="Search projects">
        {#snippet children({ id })}
          <input
            {id}
            class="input"
            type="search"
            placeholder="Name or description"
            bind:value={view.q}
            oninput={applySoon}
            onkeydown={searchKey}
          />
        {/snippet}
      </Field>
      <Field label="Visibility">
        {#snippet children({ id })}
          <select {id} class="input" bind:value={view.visibility} onchange={apply}>
            <option value="">Any</option>
            <option value="internal">Internal</option>
            <option value="private">Private</option>
          </select>
        {/snippet}
      </Field>
      <Field label="Sort">
        {#snippet children({ id })}
          <select {id} class="input" bind:value={view.sort} onchange={apply}>
            {#each Object.entries(sortLabels) as [value, label] (value)}
              <option value={value as ProjectSort}>{label}</option>
            {/each}
          </select>
        {/snippet}
      </Field>
    </div>
    <fieldset class="chips">
      <legend><Icon name="list-filter" /> Show only</legend>
      <label class="chip"><input type="checkbox" bind:checked={view.mine} onchange={apply} /> My projects</label>
      <label class="chip">
        <input type="checkbox" bind:checked={view.prerelease} onchange={apply} /> Has a pre-release
      </label>
    </fieldset>

    {#if shownCount === 0}
      <Empty>
        {noMatch}
        {#snippet action()}<Button icon="x" onclick={clearFilters}>Clear filters</Button>{/snippet}
      </Empty>
    {:else}
      {#if pinned.length}
        <section class="stack" aria-label="Pinned">
          <h2>Pinned</h2>
          <ul class="card-grid">
            {#each pinned as p (p.name)}{@render card(p)}{/each}
          </ul>
        </section>
      {/if}
      <section class="stack" aria-label="All projects">
        {#if pinned.length && rest.length}<h2>All projects</h2>{/if}
        <ul class="card-grid">
          {#each rest as p (p.name)}{@render card(p)}{/each}
        </ul>
        {#if cursor}
          <div bind:this={sentinel} class="more">
            <Button icon="chevron-down" onclick={loadMore} disabled={loadingMore}>
              {loadingMore ? 'Loading…' : 'Show more projects'}
            </Button>
          </div>
        {/if}
      </section>
    {/if}
  </div>
{/if}
<p class="sr-only" role="status" aria-live="polite">{announce}</p>

<style>
  .latest {
    margin-top: auto;
  }
  .pin {
    position: absolute;
    top: var(--space-2);
    right: var(--space-2);
    z-index: 1;
  }
  .more {
    display: flex;
    justify-content: center;
  }
</style>
