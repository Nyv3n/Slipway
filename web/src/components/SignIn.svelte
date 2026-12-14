<script lang="ts">
  import { SignInCard } from '@webmcp-kit/ui';
  import { logo, productName } from '../brand';
  import { session } from '../lib/session.svelte';

  const back = '/' + (location.hash.startsWith('#') ? location.hash : '');
</script>

<!-- The card draws the warning line itself, and only when it is given a reason. -->
{#snippet why()}{session.reason}{/snippet}
<SignInCard
  product={{ name: productName, logo }}
  lead="Builds and changelogs of your team's projects, for people and their agents."
  returnTo={back}
  reason={session.reason ? why : undefined}
/>
