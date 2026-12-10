<script lang="ts">
  import { session, signIn } from '../lib/session.svelte';
</script>

<section class="signin" aria-labelledby="signin-title">
  <h1 id="signin-title">PublisherMCP</h1>
  <p>Builds and changelogs of your team's projects. Sign in with your organization account to continue.</p>
  {#if session.reason}<p class="notice" role="status">{session.reason}</p>{/if}
  <button class="primary" onclick={signIn}>Sign in</button>
  <p class="hint">Only people your administrator allowed can sign in.</p>
</section>

<style>
  .signin {
    max-width: 26rem;
    margin: 12vh auto;
    padding: 2rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    text-align: center;
  }
  h1 {
    margin-top: 0;
  }
  .primary {
    font: inherit;
    padding: 0.5rem 1.5rem;
    background: var(--accent);
    color: #fff;
    border: 0;
    border-radius: 6px;
    cursor: pointer;
  }
  .hint {
    color: var(--muted);
    font-size: 0.9rem;
  }
  .notice {
    color: var(--warning);
  }
</style>
