<script lang="ts">
  // Pill badge: a release channel or a status. It always carries a word, never colour alone.
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  interface Props {
    tone?: 'release' | 'rc' | 'beta' | 'alpha' | 'success' | 'warning' | 'danger' | 'accent' | 'neutral';
    icon?: IconName;
    href?: string;
    title?: string;
    children: Snippet;
  }
  let { tone = 'neutral', icon, href, title, children }: Props = $props();
  const cls = $derived(`badge${tone === 'neutral' ? '' : ` badge-${tone}`}`);
</script>

{#if href}
  <a class="{cls} above" {href} {title}>{#if icon}<Icon name={icon} />{/if}{@render children()}</a>
{:else}
  <span class={cls} {title}>{#if icon}<Icon name={icon} />{/if}{@render children()}</span>
{/if}
