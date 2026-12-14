<script lang="ts">
  import { AllowListAdmin, Icon, PageHead, Status } from '@webmcp-kit/ui';
  // Who may sign in (admins): the kit's allow-list with accounts, admin rights and disabling, plus the
  // projects that lost their last maintainer when someone left.
  import { hrefQuery } from '@webmcp-kit/ui/lib/router';
  import { api, session } from '../lib/session.svelte';

  type ProjectRef = { name: string; display_name: string };

  let orphans = $state<ProjectRef[]>([]);
  let error = $state('');

  async function loadOrphans() {
    try {
      orphans = (await api.get<{ items: ProjectRef[] }>('/users/orphaned-projects')).items;
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void loadOrphans();
</script>

<PageHead title="People">
  {#snippet lead()}
    Only people on this list can sign in. <strong>Removing</strong> or <strong>disabling</strong> someone ends their sessions,
    agents and deploy tokens at once; project memberships stay for when they return.
  {/snippet}
</PageHead>
{#if error}<Status>{error}</Status>{/if}

{#if orphans.length > 0}
  <section class="notice notice-warning stack-sm" aria-labelledby="orphans-heading">
    <h2 id="orphans-heading" class="status status-warning">
      <Icon name="triangle-alert" size={20} /><span>Projects without a maintainer</span>
    </h2>
    <p>Add a maintainer on the project page, so someone can manage them again:</p>
    <ul>
      {#each orphans as p (p.name)}
        <li>
          <a href={hrefQuery(['projects', p.name], { tab: 'members' })}>{p.display_name}</a> <code>{p.name}</code>
        </li>
      {/each}
    </ul>
  </section>
{/if}

{#if session.me}
  <AllowListAdmin client={api} me={session.me} onchange={() => void loadOrphans()} />
{/if}
