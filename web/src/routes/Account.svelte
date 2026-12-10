<script lang="ts">
  // The signed-in person: who they are, their projects and their agents (FR-106, FR-107).
  import Agents from '../components/Agents.svelte';
  import { href } from '../lib/router';
  import { session } from '../lib/session.svelte';

  const roles = $derived(Object.entries(session.me?.roles ?? {}).sort(([a], [b]) => a.localeCompare(b)));
</script>

{#if session.me}
  <h1>{session.me.name || session.me.email}</h1>
  <p class="muted">
    {session.me.email}{#if session.admin} · administrator{/if}
  </p>

  <section aria-labelledby="projects-heading">
    <h2 id="projects-heading">Your projects</h2>
    {#if roles.length === 0}
      <p class="muted">You are not a member of any project yet. Internal projects are still visible to you.</p>
    {:else}
      <ul>
        {#each roles as [project, role] (project)}
          <li><a href={href('projects', project)}>{project}</a> <span class="muted">{role}</span></li>
        {/each}
      </ul>
    {/if}
  </section>

  <Agents />
{/if}

<style>
  .muted {
    color: var(--muted);
  }
  h2 {
    font-size: 1.15rem;
  }
</style>
