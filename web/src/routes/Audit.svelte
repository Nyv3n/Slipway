<script lang="ts">
  import { AuditTable, PageHead } from '@webmcp-kit/ui';
  // The full audit log (admins): the kit's table with its action, outcome and actor filters.
  import { api } from '../lib/session.svelte';
</script>

<PageHead title="Audit log">
  {#snippet lead()}Every change and every security event, <strong>who made it and when</strong>, newest first.{/snippet}
</PageHead>

<AuditTable client={api} />
