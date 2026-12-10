<script lang="ts">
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
  import type { Page } from '../lib/guide';
  import { api } from '../lib/session.svelte';

  type ProjectItem = { name: string; display_name: string };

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
    if (!confirm(`Remove all overrides of ${project}? It will use the global settings.`)) return;
    try {
      view = await api.del<SettingsView>(projectSettingsPath(project));
      form = formOf(view);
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

  void loadProjects();
  void load();
</script>

<h1>Settings</h1>
<p class="lead">
  Global settings apply to every project; a project can override any of them. Leave a field empty to inherit.
</p>

<label class="picker">
  Scope
  <select bind:value={project} onchange={() => load()}>
    <option value="">Global (all projects)</option>
    {#each projects as p (p.name)}
      <option value={p.name}>Project {p.display_name} ({p.name})</option>
    {/each}
  </select>
</label>

{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if view && form}
  <form onsubmit={save}>
    <table>
      <thead>
        <tr>
          <th>Setting</th>
          <th>{project ? 'Override' : 'Value'}</th>
          <th>{project ? 'Inherited (global or default)' : 'Default'}</th>
          <th>Effective</th>
        </tr>
      </thead>
      <tbody>
        {#each SETTING_FIELDS as f (f.key)}
          <tr>
            <td>
              <label for="s-{f.key}">{f.label}</label>
              <div class="muted">{f.help}</div>
            </td>
            <td>
              {#if f.kind === 'bool'}
                <select id="s-{f.key}" bind:value={form[f.key]}>
                  <option value="">inherit</option>
                  <option value="true">on</option>
                  <option value="false">off</option>
                </select>
              {:else}
                <input
                  id="s-{f.key}"
                  type="number"
                  min={f.kind === 'count' ? 0 : 1}
                  step={f.kind === 'mib' ? 'any' : 1}
                  placeholder="inherit"
                  bind:value={form[f.key]}
                />
              {/if}
            </td>
            <td class="muted">{displayValue(f.key, view.inherited[f.key])}</td>
            <td><strong>{displayValue(f.key, view.effective[f.key])}</strong></td>
          </tr>
        {/each}
      </tbody>
    </table>
    <div class="actions">
      {#if saved}<span class="ok" role="status">Saved.</span>{/if}
      {#if project}<button type="button" onclick={clearOverrides}>Remove all overrides</button>{/if}
      <button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</button>
    </div>
  </form>
{/if}

<ReleaseTriggers />

<style>
  .lead,
  .muted {
    color: var(--muted);
  }
  .muted {
    font-size: 0.85rem;
  }
  .picker {
    display: inline-flex;
    gap: 0.5rem;
    align-items: center;
    margin-bottom: 1rem;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    text-align: left;
    padding: 0.5rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  input,
  select {
    font: inherit;
    padding: 0.3rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    width: 9rem;
  }
  .actions {
    display: flex;
    gap: 0.5rem;
    justify-content: flex-end;
    align-items: center;
    margin-top: 1rem;
  }
  .error {
    color: var(--danger);
  }
  .ok {
    color: var(--success);
  }
</style>
