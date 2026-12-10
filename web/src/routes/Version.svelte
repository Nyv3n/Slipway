<script lang="ts">
  import { untrack } from 'svelte';
  import CopyButton from '../components/CopyButton.svelte';
  import { openHelper } from '../lib/clipboard';
  import {
    absoluteURL,
    downloadLinkPath,
    formatBytes,
    helperLink,
    shortHash,
    sortFiles,
    versionPath,
    type DownloadLink,
    type FileInfo,
    type Version,
  } from '../lib/browse';
  import { href } from '../lib/router';
  import { api } from '../lib/session.svelte';

  interface Props {
    project: string;
    version: string;
  }
  let { project, version }: Props = $props();

  let v = $state<Version | null>(null);
  let error = $state('');
  let showHelperNote = $state(false);

  // copyFile asks for a single-use download link, then hands it to the clipboard helper (FR-065).
  let copyError = $state('');
  async function copyFile(f: FileInfo) {
    showHelperNote = true;
    copyError = '';
    try {
      const l = await api.post<DownloadLink>(downloadLinkPath(f));
      openHelper(helperLink(l));
    } catch (e) {
      copyError = e instanceof Error ? e.message : String(e);
    }
  }

  const files = $derived(sortFiles(v?.files ?? []));

  async function load() {
    error = '';
    v = null;
    try {
      v = await api.get<Version>(versionPath(project, version));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  $effect(() => {
    void project;
    void version;
    untrack(() => void load());
  });

  const fileURL = (f: FileInfo) => absoluteURL(f.download_path, location.origin);
</script>

<p class="crumbs">
  <a href={href()}>Projects</a> / <a href={href('projects', project)}>{project}</a> / <code>{version}</code>
</p>

{#if error}
  <p class="error" role="alert">{error}</p>
{:else if !v}
  <p class="muted">Loading…</p>
{:else}
  <header class="title">
    <h1>{v.version}</h1>
    <span class="chan {v.channel}">{v.channel}</span>
    {#if v.state === 'yanked'}<span class="tag" title="Hidden from listings by default">yanked</span>{/if}
  </header>
  <p class="muted">
    Published <time datetime={v.published_at}>{new Date(v.published_at).toLocaleString()}</time> by {v.published_by}
    {#if v.source}
      · Built from <code title={v.source.commit}>{v.source.commit.slice(0, 7)}</code>
      <CopyButton label="Copy commit" title="Copy the full commit id" text={v.source.commit} />
      {#if v.source.dirty}<span class="tag" title="The build included changes that were not committed">with uncommitted changes</span>{/if}
    {/if}
  </p>

  <section aria-labelledby="changelog-heading">
    <div class="section-head">
      <h2 id="changelog-heading">Changelog</h2>
      <div class="actions">
        {#if v.changelog_markdown}<CopyButton label="Copy Markdown" title="Copy the changelog as Markdown" text={v.changelog_markdown} />{/if}
        {#if v.changelog_text}<CopyButton label="Copy text" title="Copy the changelog as plain text" text={v.changelog_text} />{/if}
      </div>
    </div>
    <!-- Rendered and sanitized by the server (raw HTML escaped, only http/https/mailto links); the CSP blocks scripts. -->
    <div class="changelog">{@html v.changelog_html ?? ''}</div>
  </section>

  <section aria-labelledby="files-heading">
    <h2 id="files-heading">Files</h2>
    <table>
      <thead>
        <tr><th scope="col">File</th><th scope="col">Size</th><th scope="col">SHA-256</th><th scope="col">Actions</th></tr>
      </thead>
      <tbody>
        {#each files as f (f.name)}
          <tr>
            <td>
              <span class="fname">{f.name}</span>
              {#if f.role !== 'primary'}<span class="role">{f.role}</span>{/if}
            </td>
            <td class="num">{formatBytes(f.size)}</td>
            <td>
              <code title={f.sha256}>{shortHash(f.sha256)}</code>
              <CopyButton label="Copy" title="Copy the SHA-256 of {f.name}" text={f.sha256} />
            </td>
            <td class="actions">
              <a class="button primary" href={f.download_path} download={f.name}>Download</a>
              <CopyButton label="Copy link" title="Copy the download link of {f.name}" text={() => fileURL(f)} />
              <button type="button" class="button" onclick={() => copyFile(f)}
                title="Put the file itself on the clipboard (needs the PublisherMCP clipboard helper)">Copy file</button>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    {#if copyError}<p class="error" role="alert">{copyError}</p>{/if}
    <p class="note" class:highlight={showHelperNote}>
      <strong>Copy file</strong> puts the file itself on the Windows clipboard, ready to paste into Explorer, Discord or a
      server panel. It needs the clipboard helper: run <code>publisher-clip.exe install</code> once (no admin rights
      needed). Without it, the button does nothing; use Download instead.
    </p>
  </section>
{/if}

<style>
  .crumbs,
  .muted {
    color: var(--muted);
  }
  .title {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
  }
  .title h1 {
    margin: 0.5rem 0;
    font-family: ui-monospace, monospace;
  }
  .section-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 1rem;
    flex-wrap: wrap;
  }
  .actions {
    display: flex;
    gap: 0.4rem;
    flex-wrap: wrap;
    align-items: center;
  }
  .changelog {
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 0 1rem;
  }
  .changelog :global(pre) {
    overflow: auto;
    padding: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    text-align: left;
    padding: 0.5rem 0.6rem;
    border-bottom: 1px solid var(--border);
    vertical-align: middle;
  }
  .fname {
    font-family: ui-monospace, monospace;
    overflow-wrap: anywhere;
  }
  .role {
    margin-left: 0.4rem;
    font-size: 0.75rem;
    color: var(--muted);
  }
  .num {
    white-space: nowrap;
  }
  .button {
    font-size: 0.85rem;
    padding: 0.2rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    text-decoration: none;
    color: inherit;
    white-space: nowrap;
  }
  .button.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  .note {
    font-size: 0.85rem;
    color: var(--muted);
  }
  .note.highlight {
    color: inherit;
    border-left: 3px solid var(--accent);
    padding-left: 0.6rem;
  }
  .tag {
    font-size: 0.8rem;
    color: var(--danger);
  }
  .error {
    color: var(--danger);
  }
</style>
