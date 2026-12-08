<script lang="ts">
  import { prereleases, relativeTime, type Project } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { href } from '../lib/router';
  import { api } from '../lib/session.svelte';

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

<div class="head">
  <h1>Projects</h1>
  {#if projects && projects.length > 5}
    <input type="search" placeholder="Filter projects" aria-label="Filter projects" bind:value={query} />
  {/if}
</div>

{#if error}
  <p class="error" role="alert">{error}</p>
{:else if projects === null}
  <p class="muted">Loading…</p>
{:else if projects.length === 0}
  <p class="muted">No projects yet. An agent registers one with the <code>handshake</code> tool.</p>
{:else}
  <ul class="projects">
    {#each shown as p (p.name)}
      <li>
        <a class="name" href={href('projects', p.name)}>{p.display_name}</a>
        <code class="muted">{p.name}</code>
        {#if p.description}<p class="desc">{p.description}</p>{/if}
        <div class="latest">
          {#if p.latest_release}
            <a class="chan release" href={href('projects', p.name, 'versions', p.latest_release.version)}>
              {p.latest_release.version}
            </a>
            <span class="muted">{relativeTime(p.latest_release.published_at)}</span>
          {:else}
            <span class="muted">No release yet</span>
          {/if}
          {#each prereleases(p) as pre (pre.channel)}
            <a class="chan {pre.channel}" href={href('projects', p.name, 'versions', pre.ref.version)} title="Latest {pre.channel}">
              {pre.ref.version}
            </a>
          {/each}
        </div>
      </li>
    {:else}
      <li class="muted">No project matches “{query}”.</li>
    {/each}
  </ul>
{/if}

<style>
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    flex-wrap: wrap;
  }
  input {
    font: inherit;
    padding: 0.35rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg);
    color: inherit;
  }
  .projects {
    list-style: none;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(20rem, 1fr));
    gap: 1rem;
  }
  .projects li {
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 1rem;
  }
  .name {
    font-weight: 600;
    font-size: 1.1rem;
    margin-right: 0.5rem;
  }
  .desc {
    margin: 0.4rem 0;
  }
  .latest {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: center;
    margin-top: 0.5rem;
  }
  .muted {
    color: var(--muted);
  }
  .error {
    color: var(--danger);
  }
</style>
