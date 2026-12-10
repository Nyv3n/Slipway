<script lang="ts">
  // Loading placeholder sized like the expected content, so nothing jumps when data arrives.
  interface Props {
    kind?: 'rows' | 'cards' | 'text' | 'block';
    count?: number;
    /** Announced to screen readers. */
    label?: string;
  }
  let { kind = 'rows', count = 4, label = 'Loading…' }: Props = $props();
  const items = $derived(Array.from({ length: count }, (_, i) => i));
</script>

<div class="sk sk-{kind}" role="status" aria-label={label}>
  <span class="sr-only">{label}</span>
  {#each items as i (i)}<span class="skeleton" aria-hidden="true"></span>{/each}
</div>

<style>
  .sk {
    display: grid;
    gap: var(--space-2);
  }
  .sk-rows .skeleton {
    height: var(--row-h);
  }
  .sk-text .skeleton {
    height: var(--text-lg);
  }
  .sk-text .skeleton:last-child {
    width: 60%;
  }
  .sk-block .skeleton {
    height: 160px;
  }
  .sk-cards {
    grid-template-columns: repeat(auto-fill, minmax(min(18rem, 100%), 1fr));
    gap: var(--space-5);
  }
  .sk-cards .skeleton {
    height: 232px;
    border-radius: var(--radius-lg);
  }
</style>
