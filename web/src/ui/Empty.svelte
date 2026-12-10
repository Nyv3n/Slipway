<script lang="ts">
  // Empty state: a striped panel with one sentence and, where useful, one action.
  import type { Snippet } from 'svelte';

  let { children, action }: { children: Snippet; action?: Snippet } = $props();
</script>

<div class="empty">
  <p>{@render children()}</p>
  {#if action}{@render action()}{/if}
</div>
