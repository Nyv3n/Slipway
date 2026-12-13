<script lang="ts">
  import { Button, Icon, Status } from '@webmcp-kit/ui';
  import { logo, productName } from '../brand';
  import { session, signIn } from '../lib/session.svelte';
</script>

<main class="signin-page">
  <section class="signin" aria-labelledby="signin-title">
    <div class="edge" aria-hidden="true"></div>
    <div class="stack body">
      <div class="row brand"><span class="logo"><Icon name={logo} size={28} /></span><h1 id="signin-title">{productName}</h1></div>
      <p>
        <strong>Builds and changelogs</strong> of your team's projects. Sign in with your organization account to continue.
      </p>
      {#if session.reason}<Status kind="warning">{session.reason}</Status>{/if}
      <Button icon="circle-user" variant="primary" full onclick={signIn}>Sign in</Button>
      <p class="muted hint">Only people your administrator allowed can sign in.</p>
    </div>
  </section>
</main>

<style>
  .signin-page {
    display: grid;
    place-items: center;
    min-height: 100vh;
    padding: var(--space-4);
    background-image: var(--stripes);
  }
  .signin {
    width: min(26rem, 100%);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: var(--surface);
    overflow: hidden;
  }
  .edge {
    height: 3px;
    background: var(--gradient-brand);
  }
  .body {
    padding: var(--space-6);
  }
  .brand {
    gap: var(--space-3);
  }
  .logo {
    display: inline-flex;
    color: var(--accent-text);
  }
  h1 {
    font-size: var(--text-2xl);
  }
  .hint {
    font-size: var(--text-sm);
  }
</style>
