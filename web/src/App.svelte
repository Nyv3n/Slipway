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
  import { href, pageTitle, routeLabel } from './lib/router';
  import { loadSession, session, signOut } from './lib/session.svelte';
  import { setTheme, theme, type Theme } from './lib/theme.svelte';
  import Badge from './ui/Badge.svelte';
  import Button from './ui/Button.svelte';
  import ConfirmHost from './ui/ConfirmHost.svelte';
  import Empty from './ui/Empty.svelte';
  import Icon from './ui/Icon.svelte';
  import type { IconName } from './ui/icons';
  import Logo from './ui/Logo.svelte';
  import Menu from './ui/Menu.svelte';
  import PageHead from './ui/PageHead.svelte';
  import Skeleton from './ui/Skeleton.svelte';
  import Tabs from './ui/Tabs.svelte';
  import ToastHost from './ui/ToastHost.svelte';

  type NavItem = { label: string; link: string; route: string; icon: IconName };
  const mainNav: NavItem[] = [
    { label: 'Projects', link: href(), route: 'projects', icon: 'boxes' },
    { label: 'Changelog guide', link: href('guide'), route: 'guide', icon: 'book-open' },
  ];
  const adminNav: NavItem[] = [
    { label: 'Listeners', link: href('listeners'), route: 'listeners', icon: 'radio' },
    { label: 'Users', link: href('users'), route: 'users', icon: 'users' },
    { label: 'Settings', link: href('settings'), route: 'settings', icon: 'settings' },
    { label: 'Trash', link: href('trash'), route: 'trash', icon: 'trash-2' },
    { label: 'Audit log', link: href('audit'), route: 'audit', icon: 'history' },
  ];
  const adminRoutes = new Set(adminNav.map((n) => n.route));
  const themes: { value: Theme; label: string; icon: IconName }[] = [
    { value: 'system', label: 'System', icon: 'monitor' },
    { value: 'light', label: 'Light', icon: 'sun' },
    { value: 'dark', label: 'Dark', icon: 'moon' },
  ];

  const route = $derived(current.route);
  const onAdminPage = $derived(adminRoutes.has(route.name));

  // The phone menu: a full-height panel that opens on click and closes on navigation or Escape.
  let phoneMenu = $state(false);
  let phoneButton: HTMLButtonElement | undefined = $state();
  let phonePanel: HTMLElement | undefined = $state();
  $effect(() => {
    void route;
    phoneMenu = false;
  });
  $effect(() => {
    if (!phoneMenu) return;
    phonePanel?.querySelector<HTMLElement>('a')?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      phoneMenu = false;
      phoneButton?.focus();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  });

  $effect(() => {
    document.title = session.signedIn ? pageTitle(route) : 'Sign in · PublisherMCP';
  });

  void loadSession();
</script>

{#if session.loading && !session.signedIn}
  <main class="content"><Skeleton kind="cards" count={3} /></main>
{:else if !session.signedIn || !session.me}
  <SignIn />
{:else}
  {@const me = session.me}
  <header class="app-header">
    <div class="inner">
      <a class="brand" href={href()}><Logo /><span>PublisherMCP</span></a>
      <span class="page-name" aria-hidden="true">{routeLabel(route)}</span>

      <nav class="main-nav" aria-label="Main">
        {#each mainNav as item (item.route)}
          <a class="nav-item" href={item.link} aria-current={route.name === item.route ? 'page' : undefined}>
            <Icon name={item.icon} size={18} /><span>{item.label}</span>
          </a>
        {/each}
        {#if session.admin}
          <Menu label="Admin" icon="shield" triggerClass="nav-item" current={onAdminPage}>
            {#snippet children(close)}
              {#each adminNav as item (item.route)}
                <a class="menu-item" href={item.link} aria-current={route.name === item.route ? 'page' : undefined} onclick={close}>
                  <Icon name={item.icon} size={18} />{item.label}
                </a>
              {/each}
            {/snippet}
          </Menu>
        {/if}
      </nav>

      <button
        bind:this={phoneButton}
        type="button"
        class="btn phone-menu-button"
        aria-expanded={phoneMenu}
        aria-controls={phoneMenu ? 'phone-menu' : undefined}
        onclick={() => (phoneMenu = !phoneMenu)}
      >
        <Icon name={phoneMenu ? 'x' : 'menu'} /><span>Menu</span>
      </button>

      <Menu label="Account" icon="circle-user" triggerClass="account-button" align="right" current={route.name === 'account'} title={me.email}>
        {#snippet trigger()}
          <span class="avatar" aria-hidden="true">{initials(me)}</span>
          <span class="account-name">{me.name || me.email}</span>
          <span class="sr-only">Account menu</span>
        {/snippet}
        {#snippet children(close)}
          <div class="menu-label stack-sm">
            <strong>{me.name || me.email}</strong>
            {#if me.name}<span class="muted">{me.email}</span>{/if}
            {#if session.admin}<span><Badge tone="accent" icon="shield">Admin</Badge></span>{/if}
          </div>
          <hr class="menu-sep" />
          <a class="menu-item" href={href('account')} aria-current={route.name === 'account' ? 'page' : undefined} onclick={close}>
            <Icon name="circle-user" size={18} />Account
          </a>
          <hr class="menu-sep" />
          <div role="radiogroup" aria-labelledby="theme-label">
            <div class="menu-label eyebrow" id="theme-label">Theme</div>
            {#each themes as t (t.value)}
              <button type="button" class="menu-item" role="radio" aria-checked={theme.current === t.value} onclick={() => setTheme(t.value)}>
                <Icon name={t.icon} size={18} /><span class="grow">{t.label}</span>
                {#if theme.current === t.value}<Icon name="check" />{/if}
              </button>
            {/each}
          </div>
          <hr class="menu-sep" />
          <button type="button" class="menu-item" onclick={() => signOut()}><Icon name="log-out" size={18} />Sign out</button>
        {/snippet}
      </Menu>
    </div>
    <div class="band" aria-hidden="true"></div>

  </header>
  <!-- Outside the header: its backdrop filter would otherwise confine this fixed panel to the header. -->
  {#if phoneMenu}
    <nav class="phone-panel" id="phone-menu" aria-label="Menu" bind:this={phonePanel}>
      {#each mainNav as item (item.route)}
        <a class="phone-item" href={item.link} aria-current={route.name === item.route ? 'page' : undefined} onclick={() => (phoneMenu = false)}>
          <Icon name={item.icon} size={18} />{item.label}
        </a>
      {/each}
      {#if session.admin}
        <div class="menu-label eyebrow">Admin</div>
        {#each adminNav as item (item.route)}
          <a class="phone-item" href={item.link} aria-current={route.name === item.route ? 'page' : undefined} onclick={() => (phoneMenu = false)}>
            <Icon name={item.icon} size={18} />{item.label}
          </a>
        {/each}
      {/if}
    </nav>
  {/if}

  {#if session.admin && onAdminPage}
    <div class="admin-tabs">
      <div class="inner-tabs">
        <Tabs label="Admin pages" selected={route.name} items={adminNav.map((n) => ({ id: n.route, label: n.label, icon: n.icon, href: n.link }))} />
      </div>
    </div>
  {/if}

  <main class="content">
    {#if onAdminPage && !session.admin}
      <PageHead title="Admins only" />
      <Empty>
        This page is for administrators of PublisherMCP.
        {#snippet action()}<Button icon="boxes" href={href()}>Back to projects</Button>{/snippet}
      </Empty>
    {:else if route.name === 'projects'}
      <Projects />
    {:else if route.name === 'project'}
      <Project name={route.params.project ?? ''} tab={current.query.get('tab') ?? ''} />
    {:else if route.name === 'version'}
      <Version project={route.params.project ?? ''} version={route.params.version ?? ''} />
    {:else if route.name === 'guide'}
      <Guide />
    {:else if route.name === 'listeners'}
      <Listeners />
    {:else if route.name === 'users'}
      <Users />
    {:else if route.name === 'settings'}
      <Settings project={current.query.get('project') ?? ''} />
    {:else if route.name === 'trash'}
      <Trash />
    {:else if route.name === 'audit'}
      <Audit />
    {:else if route.name === 'authorize'}
      <Authorize />
    {:else if route.name === 'account'}
      <Account />
    {:else}
      <PageHead title="Page not found" />
      <Empty>
        There is nothing at this address.
        {#snippet action()}<Button icon="boxes" href={href()}>Back to projects</Button>{/snippet}
      </Empty>
    {/if}
  </main>
{/if}

<ConfirmHost />
<ToastHost />

<style>
  .app-header {
    position: sticky;
    top: 0;
    z-index: 20;
    background: var(--surface);
  }
  @supports (backdrop-filter: blur(1px)) {
    @media not (prefers-reduced-transparency: reduce) {
      .app-header {
        background: var(--glass-header);
        backdrop-filter: var(--glass-blur);
      }
    }
  }
  .inner {
    display: flex;
    align-items: center;
    gap: var(--space-5);
    height: var(--header-h);
    max-width: var(--content-max);
    margin: 0 auto;
    padding: 0 var(--space-5);
  }
  .band {
    height: 3px;
    background: var(--gradient-brand);
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    color: var(--fg);
    font-size: var(--text-lg);
    font-weight: 600;
    text-decoration: none;
  }
  .page-name {
    display: none;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
    color: var(--fg-muted);
  }
  .main-nav {
    display: flex;
    align-items: stretch;
    gap: var(--space-5);
    flex: 1;
    height: 100%;
  }
  .main-nav :global(.menu) {
    height: 100%;
  }
  .app-header :global(.nav-item) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 100%;
    padding: 0;
    border: 0;
    border-bottom: 2px solid transparent;
    border-top: 2px solid transparent;
    background: none;
    color: var(--fg-muted);
    font-size: var(--text-md);
    font-weight: 500;
    text-decoration: none;
    white-space: nowrap;
    cursor: pointer;
    transition: color var(--dur-fast) var(--ease-out);
  }
  .app-header :global(.nav-item:hover) {
    color: var(--fg);
  }
  .app-header :global(.nav-item[aria-current='page']) {
    color: var(--fg);
    border-bottom-color: var(--accent-solid);
  }
  .app-header :global(.account-button) {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--control-h);
    padding: 0 var(--space-2) 0 var(--space-1);
    border: 1px solid transparent;
    border-radius: var(--radius-pill);
    background: none;
    color: var(--fg);
    font-weight: 500;
    cursor: pointer;
    transition:
      background-color var(--dur-fast) var(--ease-out),
      border-color var(--dur-fast) var(--ease-out);
  }
  .app-header :global(.account-button:hover),
  .app-header :global(.account-button[aria-expanded='true']) {
    background: var(--sunken);
    border-color: var(--border);
  }
  .avatar {
    display: grid;
    place-items: center;
    width: 28px;
    height: 28px;
    border-radius: var(--radius-pill);
    background: var(--accent-subtle);
    border: 1px solid var(--accent-border);
    color: var(--accent-text);
    font-size: var(--text-xs);
    font-weight: 600;
  }
  .account-name {
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .phone-menu-button {
    display: none;
  }
  .phone-panel {
    position: fixed;
    top: calc(var(--header-h) + 3px);
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 19;
    display: flex;
    flex-direction: column;
    padding: var(--space-3) var(--space-4);
    background: var(--surface);
    overflow-y: auto;
    animation: panel-in var(--dur-base) var(--ease-out);
  }
  @keyframes panel-in {
    from {
      opacity: 0;
      transform: translateY(-4px);
    }
    to {
      opacity: 1;
      transform: none;
    }
  }
  .phone-item {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 48px;
    padding: 0 var(--space-2);
    border-bottom: 1px solid var(--border);
    color: var(--fg);
    font-size: var(--text-lg);
    font-weight: 500;
    text-decoration: none;
  }
  .phone-item[aria-current='page'] {
    color: var(--accent-text);
    box-shadow: inset 2px 0 0 var(--accent-solid);
  }
  .admin-tabs {
    background: var(--surface);
  }
  .inner-tabs {
    max-width: var(--content-max);
    margin: 0 auto;
    padding: 0 var(--space-5);
  }
  .content {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    max-width: var(--content-max);
    margin: 0 auto;
    padding: var(--space-5) var(--space-5) var(--space-8);
  }
  @media (max-width: 639.98px) {
    .inner {
      gap: var(--space-3);
      padding: 0 var(--space-4);
    }
    .brand span {
      display: none;
    }
    .page-name {
      display: block;
    }
    .main-nav {
      display: none;
    }
    .phone-menu-button {
      display: inline-flex;
    }
    .account-name {
      display: none;
    }
    .app-header :global(.account-button > .icon) {
      display: none;
    }
    .inner-tabs,
    .content {
      padding-left: var(--space-4);
      padding-right: var(--space-4);
    }
  }
  @media (min-width: 640px) {
    .phone-panel {
      display: none;
    }
  }
</style>
