<script lang="ts">
  import { Button, Dialog, Field, Skeleton, Status, Tag } from '@webmcp-kit/ui';
  // The shared release trigger catalog: authors and usage; edit and delete custom ones.
  import { actorLabel } from '../lib/browse';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import { TRIGGERS_PATH, triggerPath, type TriggerView } from '../lib/releasepolicy';
  import { api } from '../lib/session.svelte';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';

  let triggers = $state<TriggerView[] | null>(null);
  let error = $state('');
  let editing = $state<{ name: string; description: string } | null>(null);
  let busy = $state(false);

  async function load() {
    try {
      triggers = (await api.get<{ items: TriggerView[] }>(TRIGGERS_PATH)).items;
      error = '';
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }
  void load();

  async function run(action: () => Promise<unknown>, done: string) {
    busy = true;
    try {
      await action();
      editing = null;
      await load();
      toast(done);
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault();
    const e = editing;
    if (e) void run(() => api.patch(triggerPath(e.name), { description: e.description }), `Trigger ${e.name} saved.`);
  }

  async function remove(t: TriggerView) {
    const ok = await confirmAction({
      title: 'Delete release trigger',
      question: 'Delete the release trigger {}?',
      object: t.name,
      consequence: 'Agents can no longer choose it.',
      severity: 'danger',
      confirm: 'Delete',
      icon: 'trash-2',
    });
    if (ok) void run(() => api.del(triggerPath(t.name)), `Trigger ${t.name} deleted.`);
  }
</script>

<section class="stack" aria-labelledby="triggers-heading">
  <h2 id="triggers-heading">Release triggers</h2>
  <p class="muted">
    The choices agents offer for "when to release". Agents add a trigger when none fits your rule (after asking you);
    every project can use it then. <strong>Built-in triggers cannot change.</strong>
  </p>
  {#if error}<Status>{error}</Status>{/if}
  {#if triggers}
    <ul class="list">
      {#each triggers as t (t.name)}
        <li class="stack-sm">
          <div class="row">
            <code>{t.name}</code>
            <Tag>{t.builtin ? 'built-in' : `added by ${actorLabel(t.created_by)}`}</Tag>
            <span class="muted grow">{t.used_by.length ? `used by ${t.used_by.join(', ')}` : 'not used'}</span>
            {#if !t.builtin}
              <Button
                icon="pencil"
                size="sm"
                onclick={() => (editing = { name: t.name, description: t.description })}
                disabled={busy}
              >
                Edit
              </Button>
              <Button
                icon="trash-2"
                size="sm"
                variant="danger"
                onclick={() => remove(t)}
                disabled={busy || t.used_by.length > 0}
                title={t.used_by.length ? 'Used by a release policy' : undefined}
              >
                Delete
              </Button>
            {/if}
          </div>
          <p>{t.description}</p>
        </li>
      {/each}
    </ul>
  {:else if !error}
    <Skeleton kind="rows" count={3} label="Loading release triggers…" />
  {/if}
</section>

{#if editing}
  {@const e = editing}
  <Dialog open title="Edit {e.name}" size="sm" onclose={() => (editing = null)}>
    <form id="edit-trigger" class="stack" onsubmit={save}>
      <Field label="Description">
        {#snippet children({ id })}<input {id} class="input" maxlength="200" bind:value={e.description} />{/snippet}
      </Field>
      {#if error}<Status>{error}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (editing = null)} disabled={busy}>Cancel</Button>
      <Button icon="check" variant="primary" type="submit" form="edit-trigger" disabled={busy}>Save</Button>
    {/snippet}
  </Dialog>
{/if}
