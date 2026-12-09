<script lang="ts">
  // Discord message format editor with a live preview rendered by the server's formatter (FR-092, FR-093).
  import { formatBytes } from '../lib/browse';
  import {
    colorHex,
    NOTICE_PLACEHOLDERS,
    NOTICE_TYPES,
    previewBody,
    RELEASE_PLACEHOLDERS,
    type FormatForm,
    type ListenerForm,
    type PreviewView,
  } from '../lib/listeners';
  import { api } from '../lib/session.svelte';

  let { form, format = $bindable() }: { form: ListenerForm; format: FormatForm } = $props();

  let open = $state(false);
  let eventType = $state('version.published');
  let preview = $state<PreviewView | null>(null);
  let previewError = $state('');
  let seq = 0;

  const releaseHelp = RELEASE_PLACEHOLDERS.map((p) => `{${p}}`).join(' ');
  const noticeHelp = NOTICE_PLACEHOLDERS.map((p) => `{${p}}`).join(' ');

  // Re-render the preview shortly after the last change, while the editor is open.
  $effect(() => {
    if (!open) return;
    const body = previewBody(form, eventType);
    const mine = ++seq;
    const timer = setTimeout(async () => {
      try {
        const res = await api.post<PreviewView>('/listeners/preview', body);
        if (mine === seq) {
          preview = res;
          previewError = '';
        }
      } catch (e) {
        if (mine === seq) previewError = e instanceof Error ? e.message : String(e);
      }
    }, 250);
    return () => clearTimeout(timer);
  });

  function setCustomColor(on: boolean) {
    format.color = on ? format.color || '#5865f2' : '';
  }
</script>

<details class="format" bind:open>
  <summary>Message format</summary>
  <p class="muted">
    Empty fields keep the built-in message. Placeholders for releases: <code>{releaseHelp}</code>. Write
    <code>{'{{'}</code> and <code>{'}}'}</code> for literal braces.
  </p>
  <div class="cols">
    <div class="fields">
      <label>
        Text before the changelog
        <textarea bind:value={format.content} rows="2" maxlength="2000" placeholder="e.g. New {'{channel}'} build of **{'{project}'}**!"></textarea>
      </label>
      <label class="check"><input type="checkbox" bind:checked={format.hideEmbed} /> Leave out the embed</label>
      {#if !format.hideEmbed}
        <label>
          Embed title
          <input bind:value={format.title} maxlength="256" placeholder={'{project} {version}'} />
        </label>
        <label>
          Embed description
          <textarea bind:value={format.description} rows="2" maxlength="4096" placeholder={'{summary}'}></textarea>
        </label>
        <label>
          Embed footer
          <input bind:value={format.footer} maxlength="2048" placeholder="e.g. Built from {'{commit_short}'} on {'{date}'}" />
        </label>
        <div class="color">
          <label class="check">
            <input type="checkbox" checked={format.color !== ''} onchange={(e) => setCustomColor(e.currentTarget.checked)} />
            Custom color (otherwise the channel's)
          </label>
          {#if format.color !== ''}<input type="color" bind:value={format.color} aria-label="Embed color" />{/if}
        </div>
      {/if}
      <label class="check"><input type="checkbox" bind:checked={format.hideChangelog} /> Leave out the changelog</label>
      <label class="check"><input type="checkbox" bind:checked={format.hideFile} /> Leave out the file</label>
      <label>
        Bot name (optional)
        <input bind:value={format.username} maxlength="80" placeholder="The webhook's own name" />
      </label>
      <label>
        Bot avatar URL (optional)
        <input bind:value={format.avatarURL} type="url" placeholder="https://example.com/bot.png" />
      </label>
      <label>
        Mention on releases (optional)
        <input bind:value={format.mention} placeholder="Role id, here or everyone; empty: no one" />
      </label>
      <details>
        <summary>Notice texts</summary>
        <p class="muted">Placeholders: <code>{noticeHelp}</code></p>
        {#each NOTICE_TYPES as t (t)}
          <label>
            {t}
            <input bind:value={format.notices[t]} maxlength="2000" placeholder="Built-in text" />
          </label>
        {/each}
      </details>
    </div>

    <section class="preview" aria-label="Message preview">
      <label>
        Preview
        <select bind:value={eventType}>
          <option value="version.published">version.published</option>
          {#each NOTICE_TYPES as t (t)}<option value={t}>{t}</option>{/each}
        </select>
      </label>
      {#if previewError}
        <p class="error" role="alert">{previewError}</p>
      {:else if preview}
        <p class="muted">
          {preview.sample === 'latest' ? 'Latest published version.' : 'Example version: nothing published here yet.'}
        </p>
        {#each preview.messages as m, i (i)}
          <article class="msg">
            {#if i === 0}<div class="author">{m.username || 'Webhook name'}</div>{/if}
            {#if m.content}<div class="content">{m.content}</div>{/if}
            {#if m.embed}
              <div class="embed" style:border-left-color={colorHex(m.embed.color)}>
                {#if m.embed.title}<div class="etitle">{m.embed.title}</div>{/if}
                {#if m.embed.description}<div class="edesc">{m.embed.description}</div>{/if}
                {#if m.embed.footer}<div class="efooter">{m.embed.footer}</div>{/if}
              </div>
            {/if}
            {#if m.attachment}<div class="file">📎 {m.attachment.name} · {formatBytes(m.attachment.size)}</div>{/if}
          </article>
        {/each}
      {:else}
        <p class="muted">Rendering…</p>
      {/if}
    </section>
  </div>
</details>

<style>
  .format {
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 0.5rem 0.75rem;
  }
  summary {
    cursor: pointer;
    font-weight: 600;
  }
  .muted {
    color: var(--muted);
    font-size: 0.9rem;
  }
  .error {
    color: var(--danger);
  }
  code {
    overflow-wrap: anywhere;
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(18rem, 1fr));
    gap: 1rem;
  }
  .fields {
    display: grid;
    gap: 0.6rem;
    align-content: start;
  }
  label {
    display: grid;
    gap: 0.25rem;
  }
  label.check {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
  .color {
    display: flex;
    gap: 0.75rem;
    align-items: center;
  }
  input:not([type='checkbox']):not([type='color']),
  textarea,
  select {
    font: inherit;
    padding: 0.4rem;
    color: inherit;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .preview {
    display: grid;
    gap: 0.5rem;
    align-content: start;
    padding: 0.75rem;
    border-radius: 6px;
    background: #313338;
    color: #dbdee1;
  }
  .preview .muted {
    color: #949ba4;
  }
  .preview select {
    background: #1e1f22;
    border-color: #1e1f22;
  }
  .msg {
    display: grid;
    gap: 0.35rem;
  }
  .author {
    font-weight: 600;
    color: #f2f3f5;
  }
  .content,
  .edesc {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .embed {
    display: grid;
    gap: 0.3rem;
    max-width: 32rem;
    padding: 0.5rem 0.75rem;
    border-left: 4px solid;
    border-radius: 4px;
    background: #2b2d31;
  }
  .etitle {
    font-weight: 600;
    color: #f2f3f5;
  }
  .efooter {
    font-size: 0.8rem;
    color: #b5bac1;
  }
  .file {
    padding: 0.5rem 0.75rem;
    border-radius: 6px;
    background: #2b2d31;
    width: fit-content;
  }
</style>
