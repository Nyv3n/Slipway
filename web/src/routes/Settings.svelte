<script lang="ts">
  import { Button, Dialog, Field, PageHead, Skeleton, Status } from '@webmcp-kit/ui';
  import { untrack } from 'svelte';
  import ReleaseTriggers from '../components/ReleaseTriggers.svelte';
  import {
    bodyOf,
    displayValue,
    formOf,
    projectSettingsPath,
    SETTING_FIELDS,
    type SettingField,
    type SettingsForm,
    type SettingsView,
  } from '../lib/admin';
  import { confirmAction } from '@webmcp-kit/ui/lib/confirm.svelte';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';

  type ProjectItem = { name: string; display_name: string };

  interface Props {
    /** Project to open with (from "#/settings?project=…"); '' = global. */
    project?: string;
  }
  let { project: initial = '' }: Props = $props();

  let projects = $state<ProjectItem[]>([]);
  let project = $state(''); // '' = global
  let view = $state<SettingsView | null>(null);
  let form = $state<SettingsForm | null>(null);
  let error = $state('');
  let saving = $state(false);
  let saved = $state(false);
  /** The setting being edited in the dialog, with its own copy of the form. */
  let editing = $state<{ field: SettingField; form: SettingsForm; error: string } | null>(null);

  function message(e: unknown): string {
    return e instanceof Error ? e.message : String(e);
  }

  async function load() {
    error = '';
    saved = false;
    try {
      view = await api.get<SettingsView>(projectSettingsPath(project));
      form = formOf(view);
    } catch (e) {
      view = null;
      error = message(e);
    }
  }

  function startEdit(field: SettingField) {
    if (!form) return;
    editing = { field, form: { ...form }, error: '' };
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const current = editing;
    if (!current) return;
    saving = true;
    current.error = '';
    saved = false;
    try {
      view = await api.put<SettingsView>(projectSettingsPath(project), bodyOf(current.form));
      form = formOf(view);
      editing = null;
      saved = true;
    } catch (e) {
      current.error = message(e);
    } finally {
      saving = false;
    }
  }

  async function clearOverrides() {
    const ok = await confirmAction({
      title: 'Remove all overrides',
      question: 'Remove all overrides of {}?',
      object: project,
      consequence: 'It will use the global settings.',
      severity: 'warning',
      confirm: 'Remove all overrides',
      icon: 'rotate-ccw',
    });
    if (!ok) return;
    try {
      view = await api.del<SettingsView>(projectSettingsPath(project));
      form = formOf(view);
      saved = true;
    } catch (e) {
      error = message(e);
    }
  }

  async function loadProjects() {
    try {
      projects = (await api.get<Page<ProjectItem>>('/projects')).items;
    } catch (e) {
      error = message(e);
    }
  }

  // The scope follows the link the page was opened with (project page → Settings).
  $effect(() => {
    const opened = initial;
    untrack(() => {
      project = opened;
      void load();
    });
  });
  void loadProjects();
</script>

<PageHead title="Settings">
  {#snippet lead()}
    Global settings apply to every project; a project can override any of them. <strong>
      Leave a field empty to inherit.
    </strong>
  {/snippet}
</PageHead>

<div class="picker">
  <Field label="Scope">
    {#snippet children({ id })}
      <select {id} class="input" bind:value={project} onchange={() => load()}>
        <option value="">Global (all projects)</option>
        {#each projects as p (p.name)}
          <option value={p.name}>Project {p.display_name} ({p.name})</option>
        {/each}
        {#if project && !projects.some((p) => p.name === project)}<option value={project}>
            Project {project}
          </option>{/if}
      </select>
    {/snippet}
  </Field>
</div>

{#if error}<Status>{error}</Status>{/if}

{#if view && form}
  {@const f = form}
  <div class="stack">
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">Setting</th>
            <th scope="col">{project ? 'Override' : 'Value'}</th>
            <th scope="col">{project ? 'Inherited (global or default)' : 'Default'}</th>
            <th scope="col">Effective</th>
            <th scope="col"><span class="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each SETTING_FIELDS as s (s.key)}
            <tr>
              <td>
                <strong>{s.label}</strong>
                <div class="field-help">{s.help}</div>
              </td>
              <td data-label={project ? 'Override' : 'Value'}>
                {#if f[s.key] === ''}<span class="muted">inherit</span>{:else}{displayValue(
                    s.key,
                    view.values[s.key],
                  )}{/if}
              </td>
              <td data-label={project ? 'Inherited' : 'Default'} class="muted">
                {displayValue(s.key, view.inherited[s.key])}
              </td>
              <td data-label="Effective"><strong>{displayValue(s.key, view.effective[s.key])}</strong></td>
              <td class="actions">
                <Button icon="pencil" size="sm" onclick={() => startEdit(s)} aria-label="Edit {s.label}">Edit</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div class="form-actions">
      {#if saved}<Status kind="success">Saved.</Status>{/if}
      {#if project}<Button icon="rotate-ccw" onclick={clearOverrides}>Remove all overrides</Button>{/if}
    </div>
  </div>
{:else if !error}
  <Skeleton kind="rows" count={7} label="Loading settings…" />
{/if}

{#if editing}
  {@const e = editing}
  {@const s = e.field}
  <Dialog open title={s.label} size="sm" onclose={() => (editing = null)}>
    <form id="edit-setting" class="stack" onsubmit={save}>
      <Field label={s.label} help={`${s.help} Empty inherits${project ? ' the global value' : ' the default'}.`}>
        {#snippet children({ id, describedby })}
          {#if s.kind === 'bool'}
            <select {id} class="input" aria-describedby={describedby} bind:value={e.form[s.key]}>
              <option value="">inherit</option>
              <option value="true">on</option>
              <option value="false">off</option>
            </select>
          {:else}
            <input
              {id}
              class="input"
              aria-describedby={describedby}
              type="number"
              min={s.kind === 'count' ? 0 : s.kind === 'mib' ? undefined : 1}
              step={s.kind === 'mib' ? 'any' : 1}
              placeholder="inherit"
              bind:value={e.form[s.key]}
            />
          {/if}
        {/snippet}
      </Field>
      {#if e.error}<Status>{e.error}</Status>{/if}
    </form>
    {#snippet actions()}
      <Button icon="x" onclick={() => (editing = null)} disabled={saving}>Cancel</Button>
      <Button icon="check" variant="primary" type="submit" form="edit-setting" disabled={saving}>
        {saving ? 'Saving…' : 'Save'}
      </Button>
    {/snippet}
  </Dialog>
{/if}

<ReleaseTriggers />

<style>
  .picker {
    max-width: 28rem;
  }
</style>
