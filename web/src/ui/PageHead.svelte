<script lang="ts">
  // Page head: the h1 with the gradient title bar, a lead sentence and the screen's primary action.
  import type { Snippet } from 'svelte';

  interface Props {
    title: string;
    /** Monospace title (version numbers). */
    mono?: boolean;
    /** Badges and tags next to the title. */
    badges?: Snippet;
    lead?: Snippet;
    actions?: Snippet;
  }
  let { title, mono = false, badges, lead, actions }: Props = $props();
</script>

<header class="page-head">
  <div class="text">
    <div class="title">
      <h1 class:mono>{title}</h1>
      {#if badges}{@render badges()}{/if}
    </div>
    <div class="bar" aria-hidden="true"></div>
    {#if lead}<p class="lead">{@render lead()}</p>{/if}
  </div>
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</header>

<style>
  .page-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: var(--space-4);
  }
  .text {
    flex: 1 1 20rem;
    min-width: 0;
  }
  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
  }
  h1 {
    overflow-wrap: anywhere;
  }
  h1.mono {
    font-family: var(--font-mono);
    font-size: var(--text-3xl);
  }
  .bar {
    width: 48px;
    height: 3px;
    margin-top: var(--space-2);
    border-radius: var(--radius-pill);
    background: var(--gradient-brand);
  }
  .lead {
    margin-top: var(--space-3);
    max-width: 65ch;
    font-size: var(--text-lg);
    color: var(--fg-muted);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  @media (max-width: 639.98px) {
    .actions {
      flex: 1 1 100%;
      flex-direction: column;
    }
  }
</style>
