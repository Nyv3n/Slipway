<script lang="ts">
  import { SignInCard, Status } from '@webmcp-kit/ui';
  import { logo, productName } from '../brand';
  import { session } from '../lib/session.svelte';

  const back = '/' + (location.hash.startsWith('#') ? location.hash : '');
</script>

<SignInCard
  product={{ name: productName, logo }}
  lead="Builds and changelogs of your team's projects, for people and their agents."
  returnTo={back}
>
  {#snippet reason()}{#if session.reason}<Status kind="warning">{session.reason}</Status>{/if}{/snippet}
</SignInCard>
