<script lang="ts">
  import { Badge, Empty, Field, PageHead, Skeleton, Status, Tag, Time } from '@webmcp-kit/ui';
  import { roleIn } from '../lib/account';
  import { coverAngle, highlightParts, prereleases, projectInitials, type Project } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { href } from '@webmcp-kit/ui/lib/router';
  import { api, session } from '../lib/session.svelte';

  let projects = $state<Project[] | null>(null);
  let error = $state('');
  let query = $state('');

  const shown = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!projects || q === '') return projects ?? [];
    return projects.filter((p) => `${p.name} ${p.display_name} ${p.description}`.toLowerCase().includes(q));
  });

  async function load() {
    try {
      projects = (await api.get<Page<Project>>('/projects')).items;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void load();
</script>

{#snippet marked(text: string)}{#each highlightParts(text, query) as part, i (i)}{#if part.match}<mark>
        {part.text}
      </mark>{:else}{part.text}{/if}{/each}{/snippet}

<PageHead title="Projects">
  {#snippet lead()}Pick a project, or go <strong>straight to its newest build</strong> through the version badge.{/snippet}
</PageHead>

{#if error}
  <Status>{error}</Status>
{:else if projects === null}
  <Skeleton kind="cards" count={6} label="Loading projects…" />
{:else if projects.length === 0}
  <Empty>No projects yet. An agent registers one with the <code>handshake</code> tool.</Empty>
{:else}
  {#if projects.length > 5}
    <div class="filter">
      <Field label="Filter projects">
        {#snippet children({ id })}
          <input {id} class="input" type="search" placeholder="Name or description" bind:value={query} />
        {/snippet}
      </Field>
    </div>
  {/if}
  {#if shown.length === 0}
    <Empty>No project matches “{query}”.</Empty>
  {:else}
    <ul class="card-grid">
      {#each shown as p (p.name)}
        {@const role = roleIn(session.me, p.name)}
        <li class="card">
          <div class="card-cover" style:--cover-angle="{coverAngle(p.name)}deg">
            <span class="card-initials" aria-hidden="true">{projectInitials(p.display_name)}</span>
          </div>
          <div class="card-body">
            <div>
              <a class="card-link name" href={href('projects', p.name)}>{@render marked(p.display_name)}</a>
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
      {/each}
    </ul>
  {/if}
{/if}

<style>
  .filter {
    max-width: 24rem;
  }
  .latest {
    margin-top: auto;
  }
</style>
