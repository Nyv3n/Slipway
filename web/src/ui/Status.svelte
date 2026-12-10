<script lang="ts">
  // Error, warning, success or info text; the icon repeats the meaning so it never depends on colour.
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  interface Props {
    kind?: 'error' | 'warning' | 'success' | 'info';
    children: Snippet;
    id?: string;
  }
  let { kind = 'error', children, id }: Props = $props();

  const iconOf: Record<NonNullable<Props['kind']>, IconName> = {
    error: 'circle-alert',
    warning: 'triangle-alert',
    success: 'circle-check',
    info: 'info',
  };
</script>

<p class="status status-{kind}" role={kind === 'error' ? 'alert' : kind === 'info' ? undefined : 'status'} {id}>
  <Icon name={iconOf[kind]} /><span>{@render children()}</span>
</p>
