<script lang="ts">
  import { Badge, Breadcrumb, Button, CopyButton, Empty, Icon, Skeleton, Status, Tag } from '@webmcp-kit/ui';
  import { untrack } from 'svelte';
  import { openHelper } from '../lib/helper';
  import {
    absoluteURL,
    actorLabel,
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
  import { href } from '@webmcp-kit/ui/lib/router';
  import { api } from '../lib/session.svelte';

  interface Props {
    project: string;
    version: string;
  }
  let { project, version }: Props = $props();

  let v = $state<Version | null>(null);
  let error = $state('');
  let showHelperNote = $state(false);

  // copyFile asks for a single-use download link, then hands it to the clipboard helper.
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
  const primary = $derived(files.find((f) => f.role === 'primary') ?? null);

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

<Breadcrumb
  items={[
    { label: 'Projects', href: href() },
    { label: project, href: href('projects', project), mono: true },
    { label: version, mono: true },
  ]}
/>

{#if error}
  <Status>{error}</Status>
  <div class="row"><Button icon="boxes" href={href()}>Back to projects</Button></div>
{:else if !v}
  <Skeleton kind="rows" count={3} label="Loading version…" />
  <Skeleton kind="text" count={5} label="Loading changelog…" />
{:else}
  <header class="band">
    <div class="stack-sm grow">
      <div class="row-lg">
        <h1 class="mono">{v.version}</h1>
        <Badge tone={v.channel} icon="tag">{v.channel}</Badge>
        {#if v.state === 'yanked'}<Tag icon="eye-off" title="Hidden from listings by default">yanked</Tag>{/if}
      </div>
      <div class="bar" aria-hidden="true"></div>
      <p class="muted meta">
        Published <time datetime={v.published_at}>{new Date(v.published_at).toLocaleString()}</time> by
        <strong title={v.published_by}>{actorLabel(v.published_by)}</strong>
        {#if v.source}
          <span class="nowrap">
            · <Icon name="git-commit-horizontal" /> Built from
            <code title={v.source.commit}>{v.source.commit.slice(0, 7)}</code>
          </span>
          <CopyButton label="Copy commit" title="Copy the full commit id" text={v.source.commit} />
          {#if v.source.dirty}<Tag icon="triangle-alert" title="The build included changes that were not committed">
              with uncommitted changes
            </Tag>{/if}
        {/if}
      </p>
    </div>
    {#if primary}
      <div class="main-actions" role="group" aria-label="Main file">
        <Button
          icon="download"
          variant="primary"
          href={primary.download_path}
          download={primary.name}
          title="Download {primary.name}"
        >
          Download
        </Button>
        <Button
          icon="clipboard-copy"
          title="Put {primary.name} itself on the clipboard (needs the clipboard helper)"
          onclick={() => copyFile(primary)}
        >
          Copy file
        </Button>
      </div>
    {/if}
  </header>

  <section class="stack" aria-labelledby="changelog-heading">
    <div class="section-head">
      <h2 id="changelog-heading">Changelog</h2>
      <div class="row">
        {#if v.changelog_markdown}<CopyButton
            label="Copy Markdown"
            title="Copy the changelog as Markdown"
            text={v.changelog_markdown}
          />{/if}
        {#if v.changelog_text}<CopyButton
            label="Copy text"
            title="Copy the changelog as plain text"
            text={v.changelog_text}
          />{/if}
      </div>
    </div>
    {#if v.changelog_html}
      <!-- Rendered and sanitized by the server (raw HTML escaped, only http/https/mailto links); the CSP blocks scripts. -->
      <div class="changelog reading">{@html v.changelog_html}</div>
    {:else}
      <Empty>This version has no changelog.</Empty>
    {/if}
  </section>

  <section class="stack" aria-labelledby="files-heading">
    <h2 id="files-heading">Files</h2>
    <div class="table-wrap">
      <table class="table table-stack">
        <thead>
          <tr>
            <th scope="col">File</th><th scope="col">Size</th><th scope="col">SHA-256</th><th scope="col">
              <span class="sr-only">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {#each files as f (f.name)}
            <tr>
              <td data-label="File">
                <span class="fname mono">{f.name}</span>
                {#if f.role !== 'primary'}<Tag>{f.role}</Tag>{/if}
              </td>
              <td data-label="Size" class="num">{formatBytes(f.size)}</td>
              <td data-label="SHA-256">
                <span class="row nowrap">
                  <code title={f.sha256}>{shortHash(f.sha256)}</code>
                  <CopyButton label="Copy SHA-256" title="Copy the SHA-256 of {f.name}" text={f.sha256} iconOnly />
                </span>
              </td>
              <td class="actions">
                <div class="row">
                  <Button icon="download" size="sm" href={f.download_path} download={f.name}>Download</Button>
                  <CopyButton
                    label="Copy link"
                    icon="link"
                    title="Copy the download link of {f.name}"
                    text={() => fileURL(f)}
                  />
                  <Button
                    icon="clipboard-copy"
                    size="sm"
                    title="Put the file itself on the clipboard (needs the Slipway clipboard helper)"
                    onclick={() => copyFile(f)}
                  >
                    Copy file
                  </Button>
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if copyError}<Status>{copyError}</Status>{/if}
    <div class:notice={showHelperNote}>
      <Status kind="info">
        <strong>Copy file</strong> puts the file itself on the Windows clipboard, ready to paste into Explorer, Discord
        or a server panel. It needs the clipboard helper: run <code>slipway-clip.exe install</code> once (no admin
        rights needed).
        <strong>Without it, the button does nothing</strong>; use Download instead.
      </Status>
    </div>
  </section>
{/if}

<style>
  .band {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: var(--space-4);
    padding: var(--space-5);
    border-radius: var(--radius-lg);
    background: var(--sunken);
  }
  h1 {
    font-size: var(--text-3xl);
    overflow-wrap: anywhere;
  }
  .bar {
    width: 48px;
    height: 3px;
    border-radius: var(--radius-pill);
    background: var(--gradient-brand);
  }
  .meta {
    line-height: 2;
  }
  .meta :global(.btn),
  .meta :global(.tag) {
    vertical-align: middle;
  }
  .main-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .fname {
    overflow-wrap: anywhere;
  }
  @media (max-width: 639.98px) {
    .band {
      padding: var(--space-4);
    }
    .main-actions {
      flex: 1 1 100%;
      flex-direction: column;
    }
  }
</style>
