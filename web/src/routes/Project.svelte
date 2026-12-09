<script lang="ts">
  import { untrack } from 'svelte';
  import { CHANNELS, projectPath, relativeTime, versionsPath, type Channel, type Project, type Version } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { href } from '../lib/router';
  import ProjectAdmin from '../components/ProjectAdmin.svelte';
  import ReleasePolicy from '../components/ReleasePolicy.svelte';
  import { api, session } from '../lib/session.svelte';

  interface Props {
    name: string;
  }
  let { name }: Props = $props();

  let project = $state<Project | null>(null);
  let versions = $state<Version[]>([]);
  let cursor = $state<string | null>(null);
  let loading = $state(false);
  let error = $state('');

  let channels = $state<Channel[]>([...CHANNELS]);
  let includeYanked = $state(false);

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function loadVersions(more: boolean) {
    if (channels.length === 0) {
      versions = [];
      cursor = null;
      return;
    }
    loading = true;
    try {
      const page = await api.get<Page<Version>>(
        versionsPath(name, { channels, includeYanked }, more ? cursor : null),
      );
      versions = more ? [...versions, ...page.items] : page.items;
      cursor = page.next_cursor;
    } catch (e) {
      error = message(e);
    } finally {
      loading = false;
    }
  }

  async function load() {
    error = '';
    project = null;
    try {
      project = await api.get<Project>(projectPath(name));
      await loadVersions(false);
    } catch (e) {
      error = message(e);
    }
  }

  // Reload when navigating between projects; only `name` is a dependency.
  $effect(() => {
    void name;
    untrack(() => void load());
  });

  function toggle(ch: Channel, on: boolean) {
    channels = on ? [...channels, ch] : channels.filter((c) => c !== ch);
    void loadVersions(false);
  }
</script>

<p class="crumbs"><a href={href()}>Projects</a> / <code>{name}</code></p>

{#if error}
  <p class="error" role="alert">{error}</p>
{/if}

{#if project}
  <h1>{project.display_name}</h1>
  {#if project.description}<p class="desc">{project.description}</p>{/if}
  {#if session.signedIn}
    <ProjectAdmin
      {project}
      onchange={(p) => {
        if (p === null) location.hash = href();
        else if (project) project = { ...project, ...p };
      }}
    />
  {/if}
  <ReleasePolicy project={project.name} canEdit={session.signedIn} />
  <p class="muted">
    Latest release:
    {#if project.latest_release}
      <a href={href('projects', name, 'versions', project.latest_release.version)}>{project.latest_release.version}</a>
    {:else}none yet{/if}
    · <a href={href('guide')}>Changelog guide</a>
  </p>

  <fieldset class="filters">
    <legend>Show</legend>
    {#each CHANNELS as ch (ch)}
      <label>
        <input type="checkbox" checked={channels.includes(ch)} onchange={(e) => toggle(ch, e.currentTarget.checked)} />
        {ch === 'rc' ? 'release candidates' : ch === 'release' ? 'releases' : ch}
      </label>
    {/each}
    <label>
      <input type="checkbox" bind:checked={includeYanked} onchange={() => loadVersions(false)} />
      yanked
    </label>
  </fieldset>

  {#if versions.length === 0 && !loading}
    <p class="muted">No versions match.</p>
  {:else}
    <table>
      <thead>
        <tr><th scope="col">Version</th><th scope="col">Channel</th><th scope="col">Published</th><th scope="col">Summary</th></tr>
      </thead>
      <tbody>
        {#each versions as v (v.version)}
          <tr class:yanked={v.state === 'yanked'}>
            <td><a href={href('projects', name, 'versions', v.version)}>{v.version}</a></td>
            <td><span class="chan {v.channel}">{v.channel}</span>{#if v.state === 'yanked'} <span class="tag">yanked</span>{/if}</td>
            <td title={new Date(v.published_at).toLocaleString()}>{relativeTime(v.published_at)}</td>
            <td class="summary">{v.summary ?? ''}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if cursor}
      <button onclick={() => loadVersions(true)} disabled={loading}>{loading ? 'Loading…' : 'Older versions'}</button>
    {/if}
  {/if}
{:else if !error}
  <p class="muted">Loading…</p>
{/if}

<style>
  .crumbs,
  .muted {
    color: var(--muted);
  }
  .desc {
    margin-top: -0.5rem;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    margin: 1rem 0;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    text-align: left;
    padding: 0.4rem 0.6rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  td:first-child {
    white-space: nowrap;
    font-family: ui-monospace, monospace;
  }
  .summary {
    color: var(--muted);
  }
  .yanked td {
    opacity: 0.6;
  }
  .tag {
    font-size: 0.75rem;
    color: var(--danger);
  }
  .error {
    color: var(--danger);
  }
  button {
    margin-top: 1rem;
  }
</style>
