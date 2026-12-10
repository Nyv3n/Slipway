<script lang="ts">
  import SignIn from './components/SignIn.svelte';
  import Account from './routes/Account.svelte';
  import Guide from './routes/Guide.svelte';
  import Listeners from './routes/Listeners.svelte';
  import Audit from './routes/Audit.svelte';
  import Authorize from './routes/Authorize.svelte';
  import Settings from './routes/Settings.svelte';
  import Trash from './routes/Trash.svelte';
  import Users from './routes/Users.svelte';
  import Project from './routes/Project.svelte';
  import Projects from './routes/Projects.svelte';
  import Version from './routes/Version.svelte';
  import { initials } from './lib/account';
  import { current } from './lib/location.svelte';
  import { href } from './lib/router';
  import { loadSession, session, signOut } from './lib/session.svelte';

  type NavItem = { label: string; link: string; route: string; admin?: boolean };
  const nav: NavItem[] = [
    { label: 'Projects', link: href(), route: 'projects' },
    { label: 'Changelog guide', link: href('guide'), route: 'guide' },
    { label: 'Listeners', link: href('listeners'), route: 'listeners', admin: true },
    { label: 'Users', link: href('users'), route: 'users', admin: true },
    { label: 'Settings', link: href('settings'), route: 'settings', admin: true },
    { label: 'Trash', link: href('trash'), route: 'trash', admin: true },
    { label: 'Audit log', link: href('audit'), route: 'audit', admin: true },
  ];
  const adminRoutes = new Set(nav.filter((n) => n.admin).map((n) => n.route));

  const route = $derived(current.route);
  const visibleNav = $derived(nav.filter((n) => !n.admin || session.admin));

  void loadSession();
</script>

{#if session.loading && !session.signedIn}
  <p class="loading">Loading…</p>
{:else if !session.signedIn || !session.me}
  <SignIn />
{:else}
  <header>
    <a class="brand" href={href()}>PublisherMCP</a>
    <nav aria-label="Main">
      {#each visibleNav as item (item.route)}
        <a href={item.link} aria-current={route.name === item.route ? 'page' : undefined}>{item.label}</a>
      {/each}
    </nav>
    <div class="account">
      <a class="who" href={href('account')} title={session.me.email} aria-current={route.name === 'account' ? 'page' : undefined}>
        <span class="avatar" aria-hidden="true">{initials(session.me)}</span>
        {session.me.name || session.me.email}
      </a>
      {#if session.admin}<span class="badge">Admin</span>{/if}
      <button onclick={() => signOut()}>Sign out</button>
    </div>
  </header>

  <main>
    {#if adminRoutes.has(route.name) && !session.admin}
      <h1>Admins only</h1>
      <p>This page is for administrators of PublisherMCP.</p>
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
    {:else if route.name === 'users'}
      <Users />
    {:else if route.name === 'settings'}
      <Settings />
    {:else if route.name === 'trash'}
      <Trash />
    {:else if route.name === 'audit'}
      <Audit />
    {:else if route.name === 'authorize'}
      <Authorize />
    {:else if route.name === 'account'}
      <Account />
    {:else}
      <h1>Page not found</h1>
      <p><a href={href()}>Back to projects</a></p>
    {/if}
  </main>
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
  .loading {
    padding: 2rem;
    color: var(--muted);
  }
  main {
    padding: 1.5rem;
    max-width: 72rem;
  }
</style>
