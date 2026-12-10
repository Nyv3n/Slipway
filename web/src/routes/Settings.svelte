<script lang="ts">
  import { untrack } from 'svelte';
  import ReleaseTriggers from '../components/ReleaseTriggers.svelte';
  import {
    bodyOf,
    displayValue,
    formOf,
    projectSettingsPath,
    SETTING_FIELDS,
    type SettingsForm,
    type SettingsView,
  } from '../lib/admin';
  import { confirmAction } from '../lib/confirm.svelte';
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';
  import Button from '../ui/Button.svelte';
  import Field from '../ui/Field.svelte';
  import PageHead from '../ui/PageHead.svelte';
  import Skeleton from '../ui/Skeleton.svelte';
  import Status from '../ui/Status.svelte';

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

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!form) return;
    saving = true;
    error = '';
    saved = false;
    try {
      view = await api.put<SettingsView>(projectSettingsPath(project), bodyOf(form));
      form = formOf(view);
      saved = true;
    } catch (e) {
      error = message(e);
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
    Global settings apply to every project; a project can override any of them. <strong>Leave a field empty to inherit.</strong>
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
        {#if project && !projects.some((p) => p.name === project)}<option value={project}>Project {project}</option>{/if}
      </select>
    {/snippet}
  </Field>
</div>

{#if error}<Status>{error}</Status>{/if}

{#if view && form}
  {@const f = form}
  <form class="stack" onsubmit={save}>
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">Setting</th>
            <th scope="col">{project ? 'Override' : 'Value'}</th>
            <th scope="col">{project ? 'Inherited (global or default)' : 'Default'}</th>
            <th scope="col">Effective</th>
          </tr>
        </thead>
        <tbody>
          {#each SETTING_FIELDS as s (s.key)}
            <tr>
              <td>
                <label class="field-label" for="s-{s.key}">{s.label}</label>
                <div class="field-help" id="s-{s.key}-help">{s.help}</div>
              </td>
              <td data-label={project ? 'Override' : 'Value'}>
                {#if s.kind === 'bool'}
                  <select id="s-{s.key}" class="input input-narrow" aria-describedby="s-{s.key}-help" bind:value={f[s.key]}>
                    <option value="">inherit</option>
                    <option value="true">on</option>
                    <option value="false">off</option>
                  </select>
                {:else}
                  <input
                    id="s-{s.key}"
                    class="input value"
                    aria-describedby="s-{s.key}-help"
                    type="number"
                    min={s.kind === 'count' ? 0 : s.kind === 'mib' ? undefined : 1}
                    step={s.kind === 'mib' ? 'any' : 1}
                    placeholder="inherit"
                    bind:value={f[s.key]}
                  />
                {/if}
              </td>
              <td data-label={project ? 'Inherited' : 'Default'} class="muted">{displayValue(s.key, view.inherited[s.key])}</td>
              <td data-label="Effective"><strong>{displayValue(s.key, view.effective[s.key])}</strong></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div class="form-actions">
      {#if saved}<Status kind="success">Saved.</Status>{/if}
      {#if project}<Button icon="rotate-ccw" onclick={clearOverrides}>Remove all overrides</Button>{/if}
      <Button icon="check" variant="primary" type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
    </div>
  </form>
{:else if !error}
  <Skeleton kind="rows" count={7} label="Loading settings…" />
{/if}

<ReleaseTriggers />

<style>
  .picker {
    max-width: 28rem;
  }
  .value {
    max-width: 10rem;
  }
</style>
