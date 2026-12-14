<script lang="ts">
  import { AgentsList, Badge, Empty, PageHead, Tabs, Tag } from '@webmcp-kit/ui';
  // The signed-in person: who they are, with tabs for their projects and their agents.
  import { href, hrefQuery } from '@webmcp-kit/ui/lib/router';
  import { api, session } from '../lib/session.svelte';

  interface Props {
    /** The tab from the address (`?tab=agents`); empty is the Projects tab. */
    tab?: string;
  }
  let { tab = '' }: Props = $props();

  const tabs = [
    { id: 'projects', label: 'Projects', icon: 'boxes' as const, href: hrefQuery(['account'], { tab: '' }) },
    { id: 'agents', label: 'Agents', icon: 'bot' as const, href: hrefQuery(['account'], { tab: 'agents' }) },
  ];
  const selected = $derived(tab === 'agents' ? 'agents' : 'projects');

  const roles = $derived(Object.entries(session.me?.roles ?? {}).sort(([a], [b]) => a.localeCompare(b)));
</script>

{#if session.me}
  {@const me = session.me}
  <PageHead title={me.name || me.email}>
    {#snippet badges()}{#if session.admin}<Badge tone="accent" icon="shield">Admin</Badge>{/if}{/snippet}
    {#snippet lead()}{me.email}{/snippet}
  </PageHead>

  <Tabs label="Account sections" items={tabs} {selected} />

  {#if selected === 'projects'}
    <section class="stack" aria-labelledby="projects-heading">
      <h2 id="projects-heading">Your projects</h2>
      {#if roles.length === 0}
        <Empty>You are not a member of any project yet. Internal projects are still visible to you.</Empty>
      {:else}
        <ul class="list">
          {#each roles as [project, role] (project)}
            <li class="spread">
              <a class="mono" href={href('projects', project)}>{project}</a>
              <Tag icon="users">{role}</Tag>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {:else}
    <AgentsList client={api} />
  {/if}
{/if}
