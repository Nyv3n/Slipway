<script lang="ts">
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  let { icon, title, children }: { icon?: IconName; title?: string; children: Snippet } = $props();
</script>

<span class="tag" {title}>{#if icon}<Icon name={icon} />{/if}{@render children()}</span>
