<script lang="ts">
  // Project members and invitations (FR-105). Maintainers add people by email, change roles and
  // remove them; everyone who reads the project sees the list.
  import type { Role } from '../lib/account';
  import { isLastMaintainer, memberPath, membersPath, sortMembers, validEmail, type Member } from '../lib/access';
  import { relativeTime } from '../lib/browse';
  import { api } from '../lib/session.svelte';

  let { project, canEdit }: { project: string; canEdit: boolean } = $props();

  let members = $state<Member[] | null>(null);
  let error = $state('');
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

  async function act(fn: () => Promise<unknown>) {
    busy = true;
    error = '';
    try {
      await fn();
      await load();
    } catch (e) {
      error = message(e);
    } finally {
      busy = false;
    }
  }

  function add(e: SubmitEvent) {
    e.preventDefault();
    if (!validEmail(email)) {
      error = 'Enter an email address.';
      return;
    }
    void act(async () => {
      await api.post(membersPath(project), { email: email.trim(), role });
      email = '';
    });
  }

  function setRole(m: Member, r: Role) {
    void act(() => api.patch(memberPath(project, m.id), { role: r }));
  }

  function remove(m: Member) {
    const who = m.name || m.email;
    if (!confirm(m.pending ? `Withdraw the invitation of ${who}?` : `Remove ${who} from ${project}?`)) return;
    void act(() => api.del(memberPath(project, m.id)));
  }
</script>

<section aria-labelledby="members-heading">
  <h2 id="members-heading">Members</h2>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if members}
    <table>
      <thead><tr><th scope="col">Person</th><th scope="col">Role</th><th scope="col">Added</th>{#if canEdit}<th></th>{/if}</tr></thead>
      <tbody>
        {#each members as m (m.id)}
          <tr>
            <td>
              {m.name || m.email}
              {#if m.name}<span class="muted">{m.email}</span>{/if}
              {#if m.pending}<span class="tag" title="Becomes a member at the first sign-in">invited</span>{/if}
              {#if m.disabled}<span class="tag">disabled</span>{/if}
            </td>
            <td>
              {#if canEdit}
                <select
                  aria-label="Role of {m.email}"
                  value={m.role}
                  disabled={busy || isLastMaintainer(members, m)}
                  title={isLastMaintainer(members, m) ? 'A project needs at least one maintainer' : undefined}
                  onchange={(e) => setRole(m, e.currentTarget.value as Role)}
                >
                  <option value="maintainer">maintainer</option>
                  <option value="viewer">viewer</option>
                </select>
              {:else}{m.role}{/if}
            </td>
            <td class="muted" title={new Date(m.added_at).toLocaleString()}>{relativeTime(m.added_at)} by {m.added_by}</td>
            {#if canEdit}
              <td>
                <button class="danger" onclick={() => remove(m)} disabled={busy || isLastMaintainer(members, m)}>
                  {m.pending ? 'Withdraw' : 'Remove'}
                </button>
              </td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
    {#if canEdit}
      <form class="add" onsubmit={add}>
        <label>Email <input type="email" bind:value={email} placeholder="name@example.com" required disabled={busy} /></label>
        <label>
          Role
          <select bind:value={role} disabled={busy}>
            <option value="viewer">viewer</option>
            <option value="maintainer">maintainer</option>
          </select>
        </label>
        <button type="submit" disabled={busy}>Add member</button>
      </form>
      <p class="muted">
        Viewers read the project; maintainers also publish, change its settings, members and deploy tokens. People who
        have not signed in yet are invited for 30 days.
      </p>
    {/if}
  {:else if !error}
    <p class="muted">Loading…</p>
  {/if}
</section>

<style>
  section {
    margin-top: 2rem;
  }
  h2 {
    font-size: 1.15rem;
  }
  table {
    border-collapse: collapse;
    width: 100%;
  }
  th,
  td {
    text-align: left;
    padding: 0.35rem 0.5rem;
    border-bottom: 1px solid var(--border);
  }
  .muted {
    color: var(--muted);
  }
  td .muted {
    margin-left: 0.4rem;
  }
  .tag {
    margin-left: 0.4rem;
    font-size: 0.8rem;
    padding: 0 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
  }
  .add {
    display: flex;
    gap: 0.75rem;
    align-items: end;
    flex-wrap: wrap;
    margin-top: 0.75rem;
  }
  .add label {
    display: grid;
    gap: 0.2rem;
  }
  .error {
    color: var(--danger);
  }
  .danger {
    color: var(--danger);
  }
</style>
