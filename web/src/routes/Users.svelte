<script lang="ts">
  // Accounts of everyone who signed in (admins, FR-106): make admins, disable people, and find
  // projects that lost their last maintainer.
  import type { Account } from '../lib/access';
  import { relativeTime } from '../lib/browse';
  import { href } from '../lib/router';
  import { api, session } from '../lib/session.svelte';

  type ProjectRef = { name: string; display_name: string };

  let users = $state<Account[] | null>(null);
  let orphans = $state<ProjectRef[]>([]);
  let error = $state('');
  let busy = $state(0);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function load() {
    try {
      const [u, o] = await Promise.all([
        api.get<{ items: Account[] }>('/users'),
        api.get<{ items: ProjectRef[] }>('/users/orphaned-projects'),
      ]);
      users = u.items;
      orphans = o.items;
    } catch (e) {
      error = message(e);
    }
  }
  void load();

  async function patch(u: Account, body: { admin?: boolean; disabled?: boolean }, question: string) {
    if (!confirm(question)) return;
    busy = u.id;
    error = '';
    try {
      await api.patch(`/users/${u.id}`, body);
      await load();
    } catch (e) {
      error = message(e);
    } finally {
      busy = 0;
    }
  }
</script>

<h1>Users</h1>
<p class="lead">
  Everyone on the sign-in allow-list gets an account at the first sign-in. Disabling ends a person's sessions and agents
  at once; their memberships stay for when they return.
</p>
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if orphans.length > 0}
  <section class="warn" aria-labelledby="orphans-heading">
    <h2 id="orphans-heading">Projects without a maintainer</h2>
    <p>Add a maintainer on the project page, so someone can manage them again:</p>
    <ul>
      {#each orphans as p (p.name)}<li><a href={href('projects', p.name)}>{p.display_name}</a> <code>{p.name}</code></li>{/each}
    </ul>
  </section>
{/if}

{#if users}
  <table>
    <thead>
      <tr><th scope="col">Person</th><th scope="col">Last sign-in</th><th scope="col">Admin</th><th scope="col">Status</th></tr>
    </thead>
    <tbody>
      {#each users as u (u.id)}
        {@const self = u.id === session.me?.id}
        <tr class:disabled={u.disabled}>
          <td>{u.name || u.email} {#if u.name}<span class="muted">{u.email}</span>{/if} {#if self}<span class="muted">(you)</span>{/if}</td>
          <td class="muted">{u.last_login_at ? relativeTime(u.last_login_at) : 'never'}</td>
          <td>
            <input
              type="checkbox"
              aria-label="{u.email} is an admin"
              checked={u.admin}
              disabled={busy === u.id || self}
              title={self ? 'Another admin must change your own admin rights' : undefined}
              onclick={(e) => {
                e.preventDefault();
                void patch(u, { admin: !u.admin }, u.admin ? `Remove admin rights from ${u.email}?` : `Make ${u.email} an admin? Admins see and change everything.`);
              }}
            />
          </td>
          <td>
            {#if u.disabled}
              <span class="tag">disabled</span>
              <button onclick={() => patch(u, { disabled: false }, `Enable ${u.email} again?`)} disabled={busy === u.id}>Enable</button>
            {:else}
              <button class="danger" onclick={() => patch(u, { disabled: true }, `Disable ${u.email}? Their sessions and agents stop working at once.`)} disabled={busy === u.id || self}>Disable</button>
            {/if}
          </td>
        </tr>
      {/each}
    </tbody>
  </table>
{:else if !error}
  <p class="muted">Loading…</p>
{/if}

<style>
  .lead,
  .muted {
    color: var(--muted);
  }
  table {
    border-collapse: collapse;
    width: 100%;
  }
  th,
  td {
    text-align: left;
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  tr.disabled td:first-child {
    text-decoration: line-through;
  }
  .warn {
    border: 1px solid var(--warning);
    border-radius: 6px;
    padding: 0.25rem 1rem;
    margin-bottom: 1.5rem;
  }
  h2 {
    font-size: 1.1rem;
  }
  .tag {
    font-size: 0.8rem;
    padding: 0 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
  }
  .error,
  .danger {
    color: var(--danger);
  }
</style>
