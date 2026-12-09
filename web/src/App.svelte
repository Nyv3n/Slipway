<script lang="ts">
  import SignIn from './components/SignIn.svelte';
  import Guide from './routes/Guide.svelte';
  import Listeners from './routes/Listeners.svelte';
  import Audit from './routes/Audit.svelte';
  import Stats from './routes/Stats.svelte';
  import Authorize from './routes/Authorize.svelte';
  import Settings from './routes/Settings.svelte';
  import Trash from './routes/Trash.svelte';
  import Project from './routes/Project.svelte';
  import Projects from './routes/Projects.svelte';
  import Version from './routes/Version.svelte';
  import { current } from './lib/location.svelte';
  import { href } from './lib/router';
  import { auth, session } from './lib/session.svelte';

  type NavItem = { label: string; link: string; route: string; admin?: boolean };
  const nav: NavItem[] = [
    { label: 'Projects', link: href(), route: 'projects' },
    { label: 'Changelog guide', link: href('guide'), route: 'guide' },
    { label: 'Listeners', link: href('listeners'), route: 'listeners', admin: true },
    { label: 'Settings', link: href('settings'), route: 'settings', admin: true },
    { label: 'Trash', link: href('trash'), route: 'trash', admin: true },
    { label: 'Audit log', link: href('audit'), route: 'audit', admin: true },
    { label: 'Stats', link: href('stats'), route: 'stats', admin: true },
  ];
  const adminRoutes = new Set([...nav.filter((n) => n.admin).map((n) => n.route), 'authorize']);

  let showSignIn = $state(false);
  const route = $derived(current.route);
  const visibleNav = $derived(nav.filter((n) => !n.admin || session.signedIn));
</script>

<header>
  <a class="brand" href={href()}>PublisherMCP</a>
  <nav aria-label="Main">
    {#each visibleNav as item (item.route)}
      <a href={item.link} aria-current={route.name === item.route ? 'page' : undefined}>{item.label}</a>
    {/each}
  </nav>
  <div class="account">
    {#if session.signedIn}
      <span class="badge" title="Admin actions are enabled">Admin</span>
      <button onclick={() => auth.signOut()}>Sign out</button>
    {:else}
      <button onclick={() => (showSignIn = true)}>Admin sign-in</button>
    {/if}
  </div>
</header>

{#if session.reason && !session.signedIn}
  <p class="notice" role="status">Signed out: {session.reason}</p>
{/if}

<main>
  {#if adminRoutes.has(route.name) && !session.signedIn}
    {#if route.name === 'authorize'}
      <h1>Connect an agent</h1>
      <p>An agent asks for access to PublisherMCP. Sign in with the admin token to approve or deny it.</p>
    {:else}
      <h1>Admin only</h1>
      <p>Sign in with the admin token to open this page.</p>
    {/if}
  {:else if route.name === 'projects'}
    <Projects />
  {:else if route.name === 'project'}
    <Project name={route.params.project ?? ''} />
  {:else if route.name === 'version'}
    <Version project={route.params.project ?? ''} version={route.params.version ?? ''} />
  {:else if route.name === 'guide'}
    <Guide />
  {:else if route.name === 'listeners'}
    <Listeners />
  {:else if route.name === 'settings'}
    <Settings />
  {:else if route.name === 'trash'}
    <Trash />
  {:else if route.name === 'audit'}
    <Audit />
  {:else if route.name === 'stats'}
    <Stats />
  {:else if route.name === 'authorize'}
    <Authorize />
  {:else if route.name === 'not-found'}
    <h1>Page not found</h1>
    <p><a href={href()}>Back to projects</a></p>
  {:else}
    <h1>{nav.find((n) => n.route === route.name)?.label ?? route.name}</h1>
    {#if route.params.project}<p>Project: <code>{route.params.project}</code></p>{/if}
    {#if route.params.version}<p>Version: <code>{route.params.version}</code></p>{/if}
  {/if}
</main>

{#if showSignIn}
  <SignIn onclose={() => (showSignIn = false)} />
{/if}

<style>
  :global(:root) {
    --bg: #fff;
    --fg: #1b1f24;
    --muted: #59636e;
    --border: #d1d9e0;
    --accent: #0969da;
    --danger: #cf222e;
    --success: #1a7f37;
    --warning: #9a6700;
    color-scheme: light dark;
    font-family: system-ui, sans-serif;
    line-height: 1.5;
  }
  @media (prefers-color-scheme: dark) {
    :global(:root) {
      --bg: #0d1117;
      --fg: #e6edf3;
      --muted: #9198a1;
      --border: #3d444d;
      --accent: #4493f8;
      --danger: #f85149;
      --success: #3fb950;
      --warning: #d29922;
    }
  }
  :global(body) {
    margin: 0;
    background: var(--bg);
    color: var(--fg);
  }
  :global(a) {
    color: var(--accent);
  }
  /* Channel badges, shared by all pages. */
  :global(.chan) {
    display: inline-block;
    font-size: 0.8rem;
    font-family: ui-monospace, monospace;
    padding: 0.05rem 0.5rem;
    border-radius: 999px;
    border: 1px solid currentColor;
    text-decoration: none;
    white-space: nowrap;
  }
  :global(.chan.release) {
    color: var(--success);
  }
  :global(.chan.rc) {
    color: var(--accent);
  }
  :global(.chan.beta) {
    color: var(--warning);
  }
  :global(.chan.alpha) {
    color: var(--danger);
  }
  :global(button) {
    font: inherit;
  }
  header {
    display: flex;
    align-items: center;
    gap: 1.5rem;
    padding: 0.75rem 1.5rem;
    border-bottom: 1px solid var(--border);
    flex-wrap: wrap;
  }
  .brand {
    font-weight: 600;
    color: inherit;
    text-decoration: none;
  }
  nav {
    display: flex;
    gap: 1rem;
    flex: 1;
    flex-wrap: wrap;
  }
  nav a {
    text-decoration: none;
  }
  nav a[aria-current='page'] {
    font-weight: 600;
    text-decoration: underline;
  }
  .account {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .badge {
    font-size: 0.8rem;
    padding: 0.1rem 0.5rem;
    border: 1px solid var(--accent);
    border-radius: 999px;
    color: var(--accent);
  }
  .notice {
    margin: 0;
    padding: 0.5rem 1.5rem;
    border-bottom: 1px solid var(--border);
    color: var(--danger);
  }
  main {
    padding: 1.5rem;
    max-width: 72rem;
  }
</style>
