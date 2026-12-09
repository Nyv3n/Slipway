<script lang="ts">
  import Agents from '../components/Agents.svelte';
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
  import CopyButton from '../components/CopyButton.svelte';
  import type { Page } from '../lib/guide';
  import { api, auth } from '../lib/session.svelte';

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

  let adminToken = $state('');
  let adminError = $state('');

  async function rotateAdmin() {
    if (!confirm('Issue a new admin token? The current one stops working immediately, also in other browsers.')) return;
    adminError = '';
    try {
      const res = await api.post<{ token: string }>('/admin/token');
      adminToken = res.token;
      await auth.signIn(res.token); // keep this browser signed in with the new token
    } catch (e) {
      adminError = message(e);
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

<Agents />

<ReleaseTriggers />

<section class="admin-token" aria-labelledby="admin-token-heading">
  <h2 id="admin-token-heading">Admin token</h2>
  <p class="muted">
    Rotating issues a new admin token and invalidates the current one. A token set with
    <code>PUBLISHER_ADMIN_TOKEN</code> or <code>PUBLISHER_ADMIN_TOKEN_FILE</code> must be changed there instead.
  </p>
  <button onclick={rotateAdmin}>Rotate admin token</button>
  {#if adminToken}
    <div class="secret" role="status">
      <p>New admin token (shown once; this browser already uses it):</p>
      <code>{adminToken}</code>
      <CopyButton text={adminToken} label="Copy token" title="New admin token" />
    </div>
  {/if}
  {#if adminError}<p class="error" role="alert">{adminError}</p>{/if}
</section>

<style>
  .admin-token {
    margin-top: 2rem;
  }
  h2 {
    font-size: 1.15rem;
  }
  .secret {
    margin-top: 0.75rem;
    padding: 0.5rem 0.75rem;
    border: 1px solid var(--warning);
    border-radius: 6px;
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    align-items: center;
  }
  .secret p {
    flex-basis: 100%;
    margin: 0;
  }
  code {
    overflow-wrap: anywhere;
  }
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
