<script lang="ts">
  import {
    Button,
    Combobox,
    Dialog,
    Empty,
    Field,
    Skeleton,
    Status,
    Tag,
    Time,
    type ComboboxSearch,
  } from '@webmcp-kit/ui';
  // Project members and invitations. Maintainers add people by email, change roles and
  // remove them; everyone who reads the project sees the list.
  import type { Role } from '../lib/account';
  import {
    isLastMaintainer,
    memberCandidatesPath,
    memberPath,
    membersPath,
    sortMembers,
    validEmail,
    type Member,
    type MemberCandidate,
  } from '../lib/access';
  import { actorLabel } from '../lib/browse';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { api, session } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  let { project, canEdit }: { project: string; canEdit: boolean } = $props();

  let members = $state<Member[] | null>(null);
  let error = $state('');
  let emailError = $state('');
  let email = $state('');
  let role = $state<Role>('viewer');
  let allowSignIn = $state(false);
  let busy = $state(false);
  let adding = $state(false);

  const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

  // Suggestions while typing: allow-listed people who are not members of this project yet. The field keeps
  // any typed address too (admins may add someone who is not on the list yet).
  const searchCandidates: ComboboxSearch = async (query, cursor, { limit }) => {
    const page = await api.get<{ items: MemberCandidate[]; next_cursor: string | null }>(
      memberCandidatesPath(project, query, limit, cursor),
    );
    return {
      items: page.items.map((c) => ({ value: c.email, label: c.email, detail: c.name || undefined })),
      next_cursor: page.next_cursor,
    };
  };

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

  function startAdd() {
    email = '';
    role = 'viewer';
    allowSignIn = false;
    emailError = '';
    adding = true;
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
    const body = allowSignIn ? { email: who, role: as, allow_sign_in: true } : { email: who, role: as };
    void act(async () => {
      await api.post(membersPath(project), body);
      adding = false;
    }, `${who} added as ${as}.`);
  }

  function setRole(m: Member, r: Role) {
    void act(() => api.patch(memberPath(project, m.id), { role: r }), `${m.name || m.email} is now ${r}.`);
  }

  async function remove(m: Member) {
    const who = m.name || m.email;
    const ok = await confirmAction(
      m.pending
        ? {
            title: 'Withdraw invitation',
            question: 'Withdraw the invitation of {}?',
            object: who,
            severity: 'none',
            confirm: 'Withdraw',
            icon: 'ban',
          }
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
    void act(
      () => api.del(memberPath(project, m.id)),
      m.pending ? `Invitation of ${who} withdrawn.` : `${who} removed.`,
    );
  }
</script>

<section class="stack" aria-labelledby="members-heading">
  <h2 id="members-heading">Members</h2>
  {#if canEdit && members}
    <div><Button icon="plus" variant="primary" onclick={startAdd}>Add member</Button></div>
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
                  {#if m.name}<strong>{m.name}</strong> <span class="muted">{m.email}</span>{:else}<strong>
                      {m.email}
                    </strong>{/if}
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
              <td data-label="Added" class="muted">
                <Time iso={m.added_at} /> by <span title={m.added_by}>{actorLabel(m.added_by)}</span>
              </td>
              {#if canEdit}
                <td class="actions">
                  <Button
                    icon="ban"
                    size="sm"
                    variant="danger"
                    onclick={() => remove(m)}
                    disabled={busy || last}
                    title={last ? 'A project needs at least one maintainer' : undefined}
                  >
                    {m.pending ? 'Withdraw' : 'Remove'}
                  </Button>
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

{#if adding}
  <Dialog open title="Add member" size="sm" onclose={() => (adding = false)}>
    <form id="add-member" class="stack" onsubmit={add} novalidate>
      <Field label="Email" error={emailError}>
        {#snippet children({ id, describedby, invalid })}
          <Combobox
            {id}
            {describedby}
            {invalid}
            search={searchCandidates}
            bind:query={email}
            placeholder="Name or email"
            emptyText="No one else on the allow-list matches."
            disabled={busy}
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
      {#if session.admin}
        <label class="check">
          <input type="checkbox" bind:checked={allowSignIn} disabled={busy} /> Also allow this person to sign in
        </label>
      {/if}
      <p class="field-help">
        Members must be on the sign-in allow-list{session.admin
          ? '; tick the box to add them there too'
          : '; ask an admin to add new people'}.
        <strong>Viewers</strong> read the project; <strong>maintainers</strong> also publish, change its settings, members
        and deploy tokens. People who have not signed in yet are invited for 30 days.
      </p>
      {#if error}<Status>{error}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (adding = false)} disabled={busy}>Cancel</Button>
      <Button icon="plus" variant="primary" type="submit" form="add-member" disabled={busy}>Add member</Button>
    {/snippet}
  </Dialog>
{/if}
