<script lang="ts">
  interface Crumb {
    label: string;
    href?: string;
    mono?: boolean;
  }
  let { items }: { items: Crumb[] } = $props();
</script>

<nav class="crumbs" aria-label="Breadcrumb">
  <ol>
    {#each items as c, i (i)}
      <li>
        {#if c.href}<a href={c.href} class:mono={c.mono}>{c.label}</a>
        {:else}<span class:mono={c.mono} aria-current="page">{c.label}</span>{/if}
      </li>
    {/each}
  </ol>
</nav>

<style>
  ol {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
    color: var(--fg-muted);
  }
  li + li::before {
    content: '/';
    margin-right: var(--space-2);
    color: var(--fg-muted);
  }
</style>
