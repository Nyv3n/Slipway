<script lang="ts">
  import { Button, Field, Status } from '@webmcp-kit/ui';
  // Admin actions on a project: rename, project settings, delete (moves to the trash).
  import { type ProjectRef } from '../lib/admin';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { href, hrefQuery } from '@webmcp-kit/ui/lib/router';
  import { api } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  interface Props {
    project: ProjectRef & { description?: string };
    /** Called after a change, with the updated project (or null once it was moved to the trash). */
    onchange: (project: (ProjectRef & { description?: string }) | null) => void;
  }
  let { project, onchange }: Props = $props();

  const base = $derived(`/projects/${encodeURIComponent(project.name)}`);
  let editing = $state(false);
  let displayName = $state('');
  let description = $state('');
  let error = $state('');
  let busy = $state(false);

  async function run(fn: () => Promise<void>) {
    busy = true;
    error = '';
    try {
      await fn();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  function startEdit() {
    displayName = project.display_name;
    description = project.description ?? '';
    editing = true;
  }

  function save(event: SubmitEvent) {
    event.preventDefault();
    void run(async () => {
      const p = await api.patch<ProjectRef & { description?: string }>(base, {
        display_name: displayName,
        description,
      });
      editing = false;
      toast('Project renamed.');
      onchange(p);
    });
  }

  async function remove() {
    const ok = await confirmAction({
      title: 'Delete project',
      question: 'Delete {}?',
      object: project.name,
      consequence: 'It moves to the trash with all versions.',
      severity: 'danger',
      confirm: 'Delete project',
      icon: 'trash-2',
    });
    if (!ok) return;
    void run(async () => {
      await api.del(base);
      toast(`${project.name} moved to the trash.`);
      onchange(null);
    });
  }
</script>

<section class="stack" aria-labelledby="admin-heading">
  <h2 id="admin-heading">Admin</h2>
  {#if editing}
    <form class="panel stack" onsubmit={save}>
      <Field label="Display name">
        {#snippet children({ id })}<input
            {id}
            class="input"
            bind:value={displayName}
            required
            maxlength="100"
          />{/snippet}
      </Field>
      <Field label="Description">
        {#snippet children({ id })}<textarea {id} class="input" bind:value={description} maxlength="1000" rows="3"
          ></textarea>{/snippet}
      </Field>
      {#if error}<Status>{error}</Status>{/if}
      <div class="form-actions">
        <Button icon="x" onclick={() => (editing = false)} disabled={busy}>Cancel</Button>
        <Button icon="check" variant="primary" type="submit" disabled={busy}>Save</Button>
      </div>
    </form>
  {:else}
    <div class="row">
      <Button icon="pencil" onclick={startEdit} disabled={busy}>Rename</Button>
      <Button icon="settings" href={hrefQuery(['settings'], { project: project.name })}>Settings</Button>
      <Button icon="trash-2" variant="danger" onclick={remove} disabled={busy}>Delete project</Button>
    </div>
    <p class="muted">
      Settings opens the retention and size limits <strong>for this project</strong>. A deleted project can be restored
      from the
      <a href={href('trash')}>trash</a> until its purge time.
    </p>
    {#if error}<Status>{error}</Status>{/if}
  {/if}
</section>
