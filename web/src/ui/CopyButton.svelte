<script lang="ts">
  // Copies text; the label turns into "Copied" or "Copy failed" for two seconds.
  import { copyText } from '../lib/clipboard';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  interface Props {
    /** Text to copy, or a function producing it when clicked. */
    text: string | (() => string);
    label: string;
    /** Tooltip saying what is copied, e.g. "Copy the SHA-256 of my-plugin.jar". */
    title?: string;
    icon?: IconName;
    /** Icon without a word: only inside a value cell whose column header names the value. */
    iconOnly?: boolean;
    size?: 'md' | 'sm';
    copy?: (text: string) => Promise<void>;
  }
  let { text, label, title, icon = 'copy', iconOnly = false, size = 'sm', copy = copyText }: Props = $props();

  let status = $state<'idle' | 'copied' | 'failed'>('idle');
  let timer: ReturnType<typeof setTimeout> | undefined;

  const shown = $derived(status === 'copied' ? 'Copied' : status === 'failed' ? 'Copy failed' : label);
  const shownIcon = $derived<IconName>(status === 'copied' ? 'check' : status === 'failed' ? 'circle-alert' : icon);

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

<button
  type="button"
  class="btn"
  class:btn-sm={size === 'sm'}
  class:btn-icon={iconOnly}
  title={title ?? (iconOnly ? label : undefined)}
  {onclick}
  data-status={status}
>
  <Icon name={shownIcon} /><span class:sr-only={iconOnly}>{shown}</span>
</button>
<span class="sr-only" role="status" aria-live="polite">{status === 'copied' ? `${label}: copied` : ''}</span>
