<script lang="ts">
  // The signed-in person: who they are, their projects and their agents (FR-106, FR-107).
  import Agents from '../components/Agents.svelte';
  import { href } from '../lib/router';
  import { session } from '../lib/session.svelte';
  import Badge from '../ui/Badge.svelte';
  import Empty from '../ui/Empty.svelte';
  import PageHead from '../ui/PageHead.svelte';
  import Tag from '../ui/Tag.svelte';

  const roles = $derived(Object.entries(session.me?.roles ?? {}).sort(([a], [b]) => a.localeCompare(b)));
</script>

{#if session.me}
  {@const me = session.me}
  <PageHead title={me.name || me.email}>
    {#snippet badges()}{#if session.admin}<Badge tone="accent" icon="shield">administrator</Badge>{/if}{/snippet}
    {#snippet lead()}{me.email}{/snippet}
  </PageHead>

  <section class="stack" aria-labelledby="projects-heading">
    <h2 id="projects-heading">Your projects</h2>
    {#if roles.length === 0}
      <Empty>You are not a member of any project yet. Internal projects are still visible to you.</Empty>
    {:else}
      <ul class="list">
        {#each roles as [project, role] (project)}
          <li class="spread"><a class="mono" href={href('projects', project)}>{project}</a> <Tag icon="users">{role}</Tag></li>
        {/each}
      </ul>
    {/if}
  </section>

  <Agents />
{/if}
