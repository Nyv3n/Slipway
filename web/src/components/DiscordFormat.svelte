<script lang="ts">
  import { Field, Icon, Skeleton, Status } from '@webmcp-kit/ui';
  // Discord message format editor with a live preview rendered by the server's formatter.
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

<details class="collapse" bind:open>
  <summary><Icon name="chevron-down" /> Message format</summary>
  <div class="collapse-body stack">
    <p class="field-help">
      <strong>Empty fields keep the built-in message.</strong> Placeholders for releases: <code>{releaseHelp}</code>.
      Write
      <code>{'{{'}</code> and <code>{'}}'}</code> for literal braces.
    </p>
    <div class="cols-2">
      <div class="stack">
        <Field label="Text before the changelog">
          {#snippet children({ id })}
            <textarea
              {id}
              class="input"
              bind:value={format.content}
              rows="2"
              maxlength="2000"
              placeholder="e.g. New {'{channel}'} build of **{'{project}'}**!"></textarea>
          {/snippet}
        </Field>
        <label class="check"><input type="checkbox" bind:checked={format.hideEmbed} /> Leave out the embed</label>
        {#if !format.hideEmbed}
          <Field label="Embed title">
            {#snippet children({ id })}<input
                {id}
                class="input"
                bind:value={format.title}
                maxlength="256"
                placeholder={'{project} {version}'}
              />{/snippet}
          </Field>
          <Field label="Embed description">
            {#snippet children({ id })}
              <textarea
                {id}
                class="input"
                bind:value={format.description}
                rows="2"
                maxlength="4096"
                placeholder={'{summary}'}></textarea>
            {/snippet}
          </Field>
          <Field label="Embed footer">
            {#snippet children({ id })}
              <input
                {id}
                class="input"
                bind:value={format.footer}
                maxlength="2048"
                placeholder="e.g. Built from {'{commit_short}'} on {'{date}'}"
              />
            {/snippet}
          </Field>
          <div class="row">
            <label class="check">
              <input
                type="checkbox"
                checked={format.color !== ''}
                onchange={(e) => setCustomColor(e.currentTarget.checked)}
              />
              Custom color (otherwise the channel's)
            </label>
            {#if format.color !== ''}<input
                class="input"
                type="color"
                bind:value={format.color}
                aria-label="Embed color"
              />{/if}
          </div>
        {/if}
        <label class="check">
          <input type="checkbox" bind:checked={format.hideChangelog} /> Leave out the changelog
        </label>
        <label class="check"><input type="checkbox" bind:checked={format.hideFile} /> Leave out the file</label>
        <Field label="Bot name (optional)">
          {#snippet children({ id })}<input
              {id}
              class="input"
              bind:value={format.username}
              maxlength="80"
              placeholder="The webhook's own name"
            />{/snippet}
        </Field>
        <Field label="Bot avatar URL (optional)">
          {#snippet children({ id })}<input
              {id}
              class="input"
              bind:value={format.avatarURL}
              type="url"
              placeholder="https://example.com/bot.png"
            />{/snippet}
        </Field>
        <Field label="Mention on releases (optional)" help="Role id, here or everyone; empty: no one.">
          {#snippet children({ id, describedby })}<input
              {id}
              class="input"
              aria-describedby={describedby}
              bind:value={format.mention}
            />{/snippet}
        </Field>
        <details class="collapse">
          <summary><Icon name="chevron-down" /> Notice texts</summary>
          <div class="collapse-body stack">
            <p class="field-help">Placeholders: <code>{noticeHelp}</code></p>
            {#each NOTICE_TYPES as t (t)}
              <Field label={t}>
                {#snippet children({ id })}<input
                    {id}
                    class="input"
                    bind:value={format.notices[t]}
                    maxlength="2000"
                    placeholder="Built-in text"
                  />{/snippet}
              </Field>
            {/each}
          </div>
        </details>
      </div>

      <section class="stack" aria-label="Message preview">
        <Field label="Preview">
          {#snippet children({ id })}
            <select {id} class="input" bind:value={eventType}>
              <option value="version.published">version.published</option>
              {#each NOTICE_TYPES as t (t)}<option value={t}>{t}</option>{/each}
            </select>
          {/snippet}
        </Field>
        {#if previewError}
          <Status>{previewError}</Status>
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
          <Skeleton kind="rows" count={3} label="Rendering the preview…" />
        {/if}
      </section>
    </div>
  </div>
</details>

<style>
  /*
   * The preview imitates Discord's dark theme on purpose, in both themes. These are the only colour
   * literals outside the token file.
   */
  .msg {
    padding: var(--space-3) var(--space-4);
    border-radius: var(--radius);
    background: #313338;
    color: #dbdee1;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .author {
    margin-bottom: var(--space-1);
    font-weight: 600;
    color: #f2f3f5;
  }
  .embed {
    margin-top: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border-left: 4px solid #1e1f22;
    border-radius: var(--radius-sm);
    background: #2b2d31;
  }
  .etitle {
    font-weight: 600;
    color: #f2f3f5;
  }
  .efooter {
    margin-top: var(--space-2);
    font-size: var(--text-xs);
    color: #b5bac1;
  }
  .file {
    margin-top: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border-radius: var(--radius-sm);
    background: #1e1f22;
    font-size: var(--text-sm);
  }
</style>
