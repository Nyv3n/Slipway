<script lang="ts">
  import { copyText } from '../lib/clipboard';

  interface Props {
    /** Text to copy, or a function producing it when clicked. */
    text: string | (() => string);
    label: string;
    /** Accessible description of what is copied, e.g. "SHA-256 of my-plugin.jar". */
    title?: string;
    copy?: (text: string) => Promise<void>;
  }
  let { text, label, title, copy = copyText }: Props = $props();

  let status = $state<'idle' | 'copied' | 'failed'>('idle');
  let timer: ReturnType<typeof setTimeout> | undefined;

  async function onclick() {
    clearTimeout(timer);
    try {
      await copy(typeof text === 'function' ? text() : text);
      status = 'copied';
    } catch {
      status = 'failed';
    }
    timer = setTimeout(() => (status = 'idle'), 2000);
  }
</script>

<button type="button" class="copy" {title} {onclick} data-status={status}>
  {status === 'copied' ? 'Copied' : status === 'failed' ? 'Copy failed' : label}
</button>
<span class="sr-only" role="status" aria-live="polite">{status === 'copied' ? `${label}: copied` : ''}</span>

<style>
  .copy {
    font: inherit;
    font-size: 0.85rem;
    padding: 0.2rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: none;
    color: inherit;
    cursor: pointer;
    white-space: nowrap;
  }
  .copy:hover {
    border-color: var(--accent);
  }
  .copy[data-status='copied'] {
    border-color: var(--success);
    color: var(--success);
  }
  .copy[data-status='failed'] {
    border-color: var(--danger);
    color: var(--danger);
  }
  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
</style>
