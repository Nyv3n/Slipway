<script lang="ts">
  import { AppShell, Button, Empty, Icon, PageHead, Skeleton, Tabs, type IconName } from '@webmcp-kit/ui';
  import { href } from '@webmcp-kit/ui/lib/router';
  import { logo, productName } from './brand';
  import SignIn from './components/SignIn.svelte';
  import Account from './routes/Account.svelte';
  import Audit from './routes/Audit.svelte';
  import Authorize from './routes/Authorize.svelte';
  import Device from './routes/Device.svelte';
  import Guide from './routes/Guide.svelte';
  import Listeners from './routes/Listeners.svelte';
  import People from './routes/People.svelte';
  import Project from './routes/Project.svelte';
  import Projects from './routes/Projects.svelte';
  import Settings from './routes/Settings.svelte';
  import Trash from './routes/Trash.svelte';
  import Version from './routes/Version.svelte';
  import { current } from './lib/location.svelte';
  import { loadSession, session } from './lib/session.svelte';

  const nav = [
    { id: 'projects', label: 'Projects', icon: 'boxes' as IconName, href: href() },
    { id: 'guide', label: 'Changelog guide', icon: 'book-open' as IconName, href: href('guide') },
  ];
  const adminPages: { id: string; label: string; icon: IconName; href: string }[] = [
    { id: 'listeners', label: 'Listeners', icon: 'radio', href: href('listeners') },
    { id: 'people', label: 'People', icon: 'users', href: href('people') },
    { id: 'settings', label: 'Settings', icon: 'settings', href: href('settings') },
    { id: 'trash', label: 'Trash', icon: 'trash-2', href: href('trash') },
    { id: 'audit', label: 'Audit log', icon: 'history', href: href('audit') },
  ];
  const adminRoutes = new Set(adminPages.map((n) => n.id));
  // Forms and prose read best at the readable width; lists, tables and detail pages use the kit's wide default.
  const readableRoutes = new Set(['guide', 'settings', 'account', 'authorize', 'device']);

  const route = $derived(current.route);
  const onAdminPage = $derived(adminRoutes.has(route.name));
  // Focus and title follow the page, not the tab or filter in the query.
  const routeKey = $derived(`${route.name}:${JSON.stringify(route.params)}`);
  const account = $derived(
    session.me ? { name: session.me.name, email: session.me.email, admin: session.admin } : null,
  );

  // AppShell titles signed-in pages from their h1 (also one that appears after loading); the sign-in
  // page is outside the shell, and a page still loading the session keeps the product name.
  const loading = $derived(session.loading && !session.signedIn);
  const showSignIn = $derived(!loading && (!session.signedIn || !session.me));
  $effect(() => {
    if (showSignIn) document.title = `Sign in · ${productName}`;
    else if (loading) document.title = productName;
  });

  void loadSession();
</script>

{#if loading}
  <main class="app-main"><Skeleton kind="cards" count={3} /></main>
{:else if showSignIn}
  <SignIn />
{:else}
  <AppShell
    product={{ name: productName, logo, home: href() }}
    {nav}
    current={route.name}
    {account}
    adminMenu={adminPages.map(({ label, icon, href }) => ({ label, icon, href }))}
    {routeKey}
    width={readableRoutes.has(route.name) ? 'readable' : 'wide'}
    onsignedout={() => (location.hash = '#/')}
  >
    {#snippet accountMenu(close)}
      <a
        class="menu-item"
        href={href('account')}
        aria-current={route.name === 'account' ? 'page' : undefined}
        onclick={close}
      >
        <Icon name="circle-user" size={18} />Account
      </a>
    {/snippet}
    {#if session.admin && onAdminPage}
      <Tabs
        label="Admin pages"
        selected={route.name}
        items={adminPages.map((n) => ({ id: n.id, label: n.label, icon: n.icon, href: n.href }))}
      />
    {/if}
    {#if onAdminPage && !session.admin}
      <PageHead title="Admins only" />
      <Empty>
        This page is for administrators of Slipway.
        {#snippet action()}<Button icon="boxes" href={href()}>Back to projects</Button>{/snippet}
      </Empty>
    {:else if route.name === 'projects'}
      <Projects query={current.query} />
    {:else if route.name === 'project'}
      <Project name={route.params.project ?? ''} tab={current.query.get('tab') ?? ''} />
    {:else if route.name === 'version'}
      <Version project={route.params.project ?? ''} version={route.params.version ?? ''} />
    {:else if route.name === 'guide'}
      <Guide />
    {:else if route.name === 'listeners'}
      <Listeners />
    {:else if route.name === 'people'}
      <People />
    {:else if route.name === 'settings'}
      <Settings project={current.query.get('project') ?? ''} />
    {:else if route.name === 'trash'}
      <Trash />
    {:else if route.name === 'audit'}
      <Audit />
    {:else if route.name === 'authorize'}
      <Authorize />
    {:else if route.name === 'device'}
      <Device />
    {:else if route.name === 'account'}
      <Account tab={current.query.get('tab') ?? ''} />
    {:else}
      <PageHead title="Page not found" />
      <Empty>
        There is nothing at this address.
        {#snippet action()}<Button icon="boxes" href={href()}>Back to projects</Button>{/snippet}
      </Empty>
    {/if}
  </AppShell>
{/if}
