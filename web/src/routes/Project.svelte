<script lang="ts">
  import {
    Badge,
    Breadcrumb,
    Button,
    Empty,
    Icon,
    PageHead,
    Pager,
    Skeleton,
    Status,
    Tabs,
    Tag,
    Time,
    type IconName,
  } from '@webmcp-kit/ui';
  import { untrack } from 'svelte';
  import { CHANNELS, projectPath, versionsPath, type Channel, type Project, type Version } from '../lib/browse';
  import type { Page } from '../lib/guide';
  import { href, hrefQuery } from '@webmcp-kit/ui/lib/router';
  import ProjectAdmin from '../components/ProjectAdmin.svelte';
  import ReleasePolicy from '../components/ReleasePolicy.svelte';
  import DeployTokens from '../components/DeployTokens.svelte';
  import Members from '../components/Members.svelte';
  import PinToggle from '../components/PinToggle.svelte';
  import { defaultView, listPath } from '../lib/projects';
  import ProjectAudit from '../components/ProjectAudit.svelte';
  import { canMaintain } from '../lib/account';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { api, session } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  interface Props {
    name: string;
    /** The selected tab from the URL (?tab=members); unknown or empty means Versions. */
    tab?: string;
  }
  let { name, tab = '' }: Props = $props();

  let project = $state<Project | null>(null);
  let versions = $state<Version[]>([]);
  let cursor = $state<string | null>(null);
  let loading = $state(false);
  let loaded = $state(false);
  let error = $state('');
  let listError = $state('');
  // Whether the person pinned this project (null until known; the toggle waits for it).
  let pinnedHere = $state<boolean | null>(null);

  let channels = $state<Channel[]>([...CHANNELS]);
  let includeYanked = $state(false);

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function loadVersions(more: boolean) {
    listError = '';
    if (channels.length === 0) {
      versions = [];
      cursor = null;
      return;
    }
    loading = true;
    try {
      const page = await api.get<Page<Version>>(versionsPath(name, { channels, includeYanked }, more ? cursor : null));
      versions = more ? [...versions, ...page.items] : page.items;
      cursor = page.next_cursor;
    } catch (e) {
      listError = message(e);
    } finally {
      loading = false;
      loaded = true;
    }
  }

  async function load() {
    error = '';
    project = null;
    loaded = false;
    try {
      project = await api.get<Project>(projectPath(name));
      void loadPinned();
      await loadVersions(false);
    } catch (e) {
      error = message(e);
    }
  }

  /** loadPinned learns whether the person pinned this project (from their pins, at most 50). */
  async function loadPinned() {
    pinnedHere = null;
    const forName = name;
    try {
      const pins = await api.get<{ items: { name: string }[] }>(listPath(defaultView, { pinned: 'only' }));
      if (forName === name) pinnedHere = pins.items.some((p) => p.name === name);
    } catch {
      // Without the answer the toggle stays hidden; the page works without it.
    }
  }

  // Reload when navigating between projects; only `name` is a dependency.
  $effect(() => {
    void name;
    untrack(() => void load());
  });

  const maintainer = $derived(canMaintain(session.me, name));

  type TabItem = { id: string; label: string; icon: IconName; href: string };
  const tabs = $derived.by(() => {
    const t = (id: string, label: string, icon: IconName): TabItem => ({
      id,
      label,
      icon,
      href: hrefQuery(['projects', name], { tab: id === 'versions' ? '' : id }),
    });
    return [
      t('versions', 'Versions', 'tag'),
      t('members', 'Members', 'users'),
      ...(maintainer ? [t('tokens', 'Deploy tokens', 'key-round')] : []),
      t('releases', 'Releases', 'send'),
      t('history', 'History', 'history'),
      ...(session.admin ? [t('admin', 'Admin', 'shield')] : []),
    ];
  });
  const selected = $derived(tabs.some((t) => t.id === tab) ? tab : 'versions');

  let visibilityError = $state('');
  async function toggleVisibility() {
    if (!project) return;
    const next = project.visibility === 'private' ? 'internal' : 'private';
    const ok = await confirmAction({
      title: `Make ${next}`,
      question: `Make {} ${next}?`,
      object: project.display_name,
      consequence:
        next === 'private'
          ? 'Only members and admins will see it, its versions and events.'
          : 'Everyone who can sign in will see it.',
      severity: 'warning',
      confirm: `Make ${next}`,
      icon: next === 'private' ? 'lock' : 'building-2',
    });
    if (!ok) return;
    visibilityError = '';
    try {
      project = await api.patch<Project>(projectPath(name), { visibility: next });
      toast(`${project.display_name} is now ${next}.`);
    } catch (e) {
      visibilityError = message(e);
    }
  }

  function toggle(ch: Channel, on: boolean) {
    channels = on ? [...channels, ch] : channels.filter((c) => c !== ch);
    void loadVersions(false);
  }

  const channelLabel = (ch: Channel) => (ch === 'rc' ? 'release candidates' : ch === 'release' ? 'releases' : ch);
</script>

<Breadcrumb
  items={[
    { label: 'Projects', href: href() },
    { label: name, mono: true },
  ]}
/>

{#if error}
  <Status>{error}</Status>
  <div class="row"><Button icon="boxes" href={href()}>Back to projects</Button></div>
{:else if !project}
  <Skeleton kind="text" count={3} label="Loading project…" />
  <Skeleton kind="rows" count={6} label="Loading versions…" />
{:else}
  <PageHead title={project.display_name} back={{ href: href(), label: 'Projects' }}>
    {#snippet lead()}
      {#if project?.description}{project.description}{:else}<span class="mono">{name}</span>{/if}
    {/snippet}
    {#snippet actions()}
      {#if pinnedHere !== null}
        <PinToggle project={name} pinned={pinnedHere} onchange={(on) => (pinnedHere = on)} />
      {/if}
    {/snippet}
  </PageHead>

  <div class="facts">
    <span class="row">
      {#if project.visibility === 'private'}
        <Tag icon="lock">Private</Tag> <span class="muted">Only members see this project.</span>
      {:else}
        <Tag icon="building-2">Internal</Tag> <span class="muted">Everyone who can sign in sees this project.</span>
      {/if}
      {#if maintainer}
        <Button
          variant="link"
          icon={project.visibility === 'private' ? 'building-2' : 'lock'}
          onclick={toggleVisibility}
        >
          Make {project.visibility === 'private' ? 'internal' : 'private'}
        </Button>
      {/if}
    </span>
    <span class="row">
      <span class="muted">Latest release:</span>
      {#if project.latest_release}
        <a href={href('projects', name, 'versions', project.latest_release.version)}>
          <strong class="accent mono">{project.latest_release.version}</strong>
        </a>
      {:else}<span class="muted">none yet</span>{/if}
      <span class="muted" aria-hidden="true">·</span>
      <a href={href('guide')}><Icon name="book-open" /> Changelog guide</a>
    </span>
  </div>
  {#if visibilityError}<Status>{visibilityError}</Status>{/if}

  <Tabs label="Project sections" items={tabs} {selected} />

  {#if selected === 'versions'}
    <section class="stack" aria-label="Versions">
      <fieldset class="chips">
        <legend><Icon name="list-filter" /> Show</legend>
        {#each CHANNELS as ch (ch)}
          <label class="chip">
            <input
              type="checkbox"
              checked={channels.includes(ch)}
              onchange={(e) => toggle(ch, e.currentTarget.checked)}
            />
            {channelLabel(ch)}
          </label>
        {/each}
        <label class="chip">
          <input type="checkbox" bind:checked={includeYanked} onchange={() => loadVersions(false)} />
          yanked
        </label>
      </fieldset>

      {#if listError}<Status>{listError}</Status>{/if}
      {#if !loaded}
        <Skeleton kind="rows" count={6} label="Loading versions…" />
      {:else if versions.length === 0 && !loading}
        <Empty>No versions match.</Empty>
      {:else}
        <div class="table-wrap">
          <table class="table table-stack">
            <thead>
              <tr>
                <th scope="col">Version</th><th scope="col">Channel</th><th scope="col">Published</th><th scope="col">
                  Summary
                </th>
              </tr>
            </thead>
            <tbody>
              {#each versions as v (v.version)}
                <tr class:yanked={v.state === 'yanked'} class:dim={v.state === 'yanked'}>
                  <td data-label="Version" class="nowrap">
                    <a class="mono" href={href('projects', name, 'versions', v.version)}>{v.version}</a>
                  </td>
                  <td data-label="Channel">
                    <span class="row nowrap">
                      <Badge tone={v.channel}>{v.channel}</Badge>
                      {#if v.state === 'yanked'}<Tag icon="eye-off">yanked</Tag>{/if}
                    </span>
                  </td>
                  <td data-label="Published" class="nowrap"><Time iso={v.published_at} /></td>
                  <td data-label="Summary" class="muted">{v.summary ?? ''}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
        {#if cursor}<Pager what="versions" busy={loading} onclick={() => loadVersions(true)} />{/if}
      {/if}
    </section>
  {:else if selected === 'members'}
    <Members project={project.name} canEdit={maintainer} />
  {:else if selected === 'tokens' && maintainer}
    <DeployTokens project={project.name} />
  {:else if selected === 'releases'}
    <ReleasePolicy project={project.name} canEdit={maintainer} />
  {:else if selected === 'history'}
    <ProjectAudit project={project.name} />
  {:else if selected === 'admin' && session.admin}
    <ProjectAdmin
      {project}
      onchange={(p) => {
        if (p === null) location.hash = href();
        else if (project) project = { ...project, ...p };
      }}
    />
  {/if}
{/if}

<style>
  .facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-5);
  }
</style>
