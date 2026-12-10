<script lang="ts">
  // Project members and invitations (FR-105). Maintainers add people by email, change roles and
  // remove them; everyone who reads the project sees the list.
  import type { Role } from '../lib/account';
  import { isLastMaintainer, memberPath, membersPath, sortMembers, validEmail, type Member } from '../lib/access';
  import { actorLabel } from '../lib/browse';
  import { confirmAction } from '../lib/confirm.svelte';
  import { api } from '../lib/session.svelte';
  import { toast } from '../lib/toast.svelte';
  import Button from '../ui/Button.svelte';
  import Empty from '../ui/Empty.svelte';
  import Field from '../ui/Field.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';
  import Tag from '../ui/Tag.svelte';
  import Time from '../ui/Time.svelte';

  let { project, canEdit }: { project: string; canEdit: boolean } = $props();

  let members = $state<Member[] | null>(null);
  let error = $state('');
  let emailError = $state('');
  let email = $state('');
  let role = $state<Role>('viewer');
  let busy = $state(false);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  async function load() {
    try {
      members = sortMembers((await api.get<{ items: Member[] }>(membersPath(project))).items);
    } catch (e) {
      error = message(e);
    }
  }
  $effect(() => {
    void project;
    void load();
  });

  async function act(fn: () => Promise<unknown>, done: string) {
    busy = true;
    error = '';
    try {
      await fn();
      await load();
      toast(done);
    } catch (e) {
      error = message(e);
    } finally {
      busy = false;
    }
  }

  function add(e: SubmitEvent) {
    e.preventDefault();
    emailError = '';
    if (!validEmail(email)) {
      emailError = 'Enter an email address.';
      return;
    }
    const who = email.trim();
    const as = role;
    void act(async () => {
      await api.post(membersPath(project), { email: who, role: as });
      email = '';
    }, `${who} added as ${as}.`);
  }

  function setRole(m: Member, r: Role) {
    void act(() => api.patch(memberPath(project, m.id), { role: r }), `${m.name || m.email} is now ${r}.`);
  }

  async function remove(m: Member) {
    const who = m.name || m.email;
    const ok = await confirmAction(
      m.pending
        ? { title: 'Withdraw invitation', question: 'Withdraw the invitation of {}?', object: who, severity: 'none', confirm: 'Withdraw', icon: 'ban' }
        : {
            title: 'Remove member',
            question: `Remove {} from ${project}?`,
            object: who,
            consequence: 'They lose their role in this project at once.',
            severity: 'warning',
            confirm: 'Remove',
            icon: 'ban',
          },
    );
    if (!ok) return;
    void act(() => api.del(memberPath(project, m.id)), m.pending ? `Invitation of ${who} withdrawn.` : `${who} removed.`);
  }
</script>

<section class="stack" aria-labelledby="members-heading">
  <h2 id="members-heading">Members</h2>
  {#if canEdit && members}
    <form class="panel stack-sm" onsubmit={add} novalidate>
      <div class="form-inline">
        <Field label="Email" error={emailError}>
          {#snippet children({ id, describedby, invalid })}
            <input
              {id}
              class="input"
              type="email"
              bind:value={email}
              placeholder="name@example.com"
              required
              disabled={busy}
              aria-describedby={describedby}
              aria-invalid={invalid}
            />
          {/snippet}
        </Field>
        <Field label="Role">
          {#snippet children({ id })}
            <select {id} class="input" bind:value={role} disabled={busy}>
              <option value="viewer">viewer</option>
              <option value="maintainer">maintainer</option>
            </select>
          {/snippet}
        </Field>
        <Button icon="plus" variant="primary" type="submit" disabled={busy}>Add member</Button>
      </div>
      <p class="field-help">
        <strong>Viewers</strong> read the project; <strong>maintainers</strong> also publish, change its settings, members and deploy
        tokens. People who have not signed in yet are invited for 30 days.
      </p>
    </form>
  {/if}
  {#if error}<Status>{error}</Status>{/if}
  {#if members && members.length === 0}
    <Empty>This project has no members yet.</Empty>
  {:else if members}
    {@const all = members}
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">Person</th><th scope="col">Role</th><th scope="col">Added</th>
            {#if canEdit}<th scope="col"><span class="sr-only">Actions</span></th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each all as m (m.id)}
            {@const last = isLastMaintainer(all, m)}
            <tr class:dim={m.disabled}>
              <td data-label="Person">
                <span class="row">
                  {#if m.name}<strong>{m.name}</strong> <span class="muted">{m.email}</span>{:else}<strong>{m.email}</strong>{/if}
                  {#if m.pending}<Tag title="Becomes a member at the first sign-in">invited</Tag>{/if}
                  {#if m.disabled}<Tag icon="ban">disabled</Tag>{/if}
                </span>
              </td>
              <td data-label="Role">
                {#if canEdit}
                  <select
                    class="input input-narrow"
                    aria-label="Role of {m.email}"
                    value={m.role}
                    disabled={busy || last}
                    title={last ? 'A project needs at least one maintainer' : undefined}
                    onchange={(e) => setRole(m, e.currentTarget.value as Role)}
                  >
                    <option value="maintainer">maintainer</option>
                    <option value="viewer">viewer</option>
                  </select>
                {:else}{m.role}{/if}
              </td>
              <td data-label="Added" class="muted"><Time iso={m.added_at} /> by <span title={m.added_by}>{actorLabel(m.added_by)}</span></td>
              {#if canEdit}
                <td class="actions">
                  <Button
                    icon="ban"
                    size="sm"
                    variant="danger"
                    onclick={() => remove(m)}
                    disabled={busy || last}
                    title={last ? 'A project needs at least one maintainer' : undefined}>{m.pending ? 'Withdraw' : 'Remove'}</Button
                  >
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if !error}
    <Skeleton kind="rows" count={3} label="Loading members…" />
  {/if}
</section>
