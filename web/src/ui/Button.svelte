<script lang="ts">
  // The one button (design-guide.md section 8): always an icon and a word. With `href` it renders a
  // link that looks the same. `iconOnly` is for the few places section 9.2 allows.
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  interface Props {
    icon: IconName;
    children: Snippet;
    variant?: 'default' | 'primary' | 'danger' | 'danger-solid' | 'link';
    size?: 'md' | 'sm';
    type?: 'button' | 'submit';
    href?: string;
    download?: string;
    disabled?: boolean;
    title?: string;
    /** Hide the word visually; it stays the accessible name. */
    iconOnly?: boolean;
    /** Full width on phones. */
    full?: boolean;
    onclick?: (event: MouseEvent) => void;
    [key: string]: unknown;
  }
  let {
    icon,
    children,
    variant = 'default',
    size = 'md',
    type = 'button',
    href,
    download,
    disabled = false,
    title,
    iconOnly = false,
    full = false,
    onclick,
    ...rest
  }: Props = $props();

  const cls = $derived(
    ['btn', variant !== 'default' && `btn-${variant}`, size === 'sm' && 'btn-sm', iconOnly && 'btn-icon', full && 'btn-full-phone']
      .filter(Boolean)
      .join(' '),
  );
</script>

{#if href !== undefined}
  <a class={cls} {href} {download} {title} {onclick} {...rest}>
    <Icon name={icon} /><span class:sr-only={iconOnly}>{@render children()}</span>
  </a>
{:else}
  <button class={cls} {type} {disabled} {title} {onclick} {...rest}>
    <Icon name={icon} /><span class:sr-only={iconOnly}>{@render children()}</span>
  </button>
{/if}
