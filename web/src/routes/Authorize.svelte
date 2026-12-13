<script lang="ts">
  import { ConsentPage } from '@webmcp-kit/ui';
  // Consent page of the OAuth flow: the signed-in person approves or denies an agent, which then acts
  // with their rights within the requested scope.
  import { api } from '../lib/session.svelte';

  const hash = location.hash;
  const query = hash.includes('?') ? hash.slice(hash.indexOf('?') + 1) : '';
</script>

<ConsentPage client={api} {query} ondone={(to) => window.location.assign(to)} />
