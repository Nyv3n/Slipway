<script lang="ts">
  // Accounts of everyone who signed in (admins, FR-106): make admins, disable people, and find
  // projects that lost their last maintainer.
  import type { Account } from '../lib/access';
  import { confirmAction, type ConfirmRequest } from '../lib/confirm.svelte';
  import { hrefQuery } from '../lib/router';
  import { api, session } from '../lib/session.svelte';
  import { toast } from '../lib/toast.svelte';
  import Button from '../ui/Button.svelte';
  import Icon from '../ui/Icon.svelte';
  import PageHead from '../ui/PageHead.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';
  import Tag from '../ui/Tag.svelte';
  import Time from '../ui/Time.svelte';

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

  async function patch(u: Account, body: { admin?: boolean; disabled?: boolean }, question: ConfirmRequest, done: string) {
    if (!(await confirmAction(question))) return;
    busy = u.id;
    error = '';
    try {
      await api.patch(`/users/${u.id}`, body);
      await load();
      toast(done);
    } catch (e) {
      error = message(e);
    } finally {
      busy = 0;
    }
  }

  function setAdmin(u: Account) {
    void patch(
      u,
      { admin: !u.admin },
      u.admin
        ? { title: 'Remove admin rights', question: 'Remove admin rights from {}?', object: u.email, severity: 'none', confirm: 'Remove admin rights', icon: 'shield' }
        : {
            title: 'Make admin',
            question: 'Make {} an admin?',
            object: u.email,
            consequence: 'Admins see and change everything.',
            severity: 'warning',
            confirm: 'Make admin',
            icon: 'shield',
          },
      u.admin ? `${u.email} is no longer an admin.` : `${u.email} is now an admin.`,
    );
  }

  function setDisabled(u: Account, disabled: boolean) {
    void patch(
      u,
      { disabled },
      disabled
        ? {
            title: 'Disable account',
            question: 'Disable {}?',
            object: u.email,
            consequence: 'Their sessions and agents stop working at once.',
            severity: 'danger',
            confirm: 'Disable',
            icon: 'ban',
          }
        : { title: 'Enable account', question: 'Enable {} again?', object: u.email, severity: 'none', confirm: 'Enable', icon: 'check' },
      disabled ? `${u.email} disabled.` : `${u.email} enabled.`,
    );
  }
</script>

<PageHead title="Users">
  {#snippet lead()}
    Everyone on the sign-in allow-list gets an account at the first sign-in. <strong>Disabling</strong> ends a person's sessions
    and agents at once; their memberships stay for when they return.
  {/snippet}
</PageHead>
{#if error}<Status>{error}</Status>{/if}

{#if orphans.length > 0}
  <section class="notice notice-warning stack-sm" aria-labelledby="orphans-heading">
    <h2 id="orphans-heading" class="status status-warning"><Icon name="triangle-alert" size={20} /><span>Projects without a maintainer</span></h2>
    <p>Add a maintainer on the project page, so someone can manage them again:</p>
    <ul>
      {#each orphans as p (p.name)}
        <li><a href={hrefQuery(['projects', p.name], { tab: 'members' })}>{p.display_name}</a> <code>{p.name}</code></li>
      {/each}
    </ul>
  </section>
{/if}

{#if users}
  <div class="table-wrap">
    <table class="table table-stack">
      <thead>
        <tr><th scope="col">Person</th><th scope="col">Last sign-in</th><th scope="col">Admin</th><th scope="col">Status</th></tr>
      </thead>
      <tbody>
        {#each users as u (u.id)}
          {@const self = u.id === session.me?.id}
          <tr class:dim={u.disabled}>
            <td data-label="Person">
              <span class="row">
                {#if u.name}<strong>{u.name}</strong> <span class="muted">{u.email}</span>{:else}<strong>{u.email}</strong>{/if}
                {#if self}<Tag>you</Tag>{/if}
              </span>
            </td>
            <td data-label="Last sign-in" class="muted">{#if u.last_login_at}<Time iso={u.last_login_at} />{:else}never{/if}</td>
            <td data-label="Admin">
              <label class="check" title={self ? 'Another admin must change your own admin rights' : undefined}>
                <input
                  type="checkbox"
                  aria-label="{u.email} is an admin"
                  checked={u.admin}
                  disabled={busy === u.id || self}
                  onclick={(e) => {
                    e.preventDefault();
                    setAdmin(u);
                  }}
                />
                <span class="muted">{u.admin ? 'admin' : 'no'}</span>
              </label>
            </td>
            <td data-label="Status">
              <span class="row">
                {#if u.disabled}
                  <Tag icon="ban">disabled</Tag>
                  <Button icon="check" size="sm" onclick={() => setDisabled(u, false)} disabled={busy === u.id}>Enable</Button>
                {:else}
                  <Button
                    icon="ban"
                    size="sm"
                    variant="danger"
                    onclick={() => setDisabled(u, true)}
                    disabled={busy === u.id || self}
                    title={self ? 'You cannot disable your own account' : undefined}>Disable</Button
                  >
                {/if}
              </span>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{:else if !error}
  <Skeleton kind="rows" count={4} label="Loading users…" />
{/if}
