<script lang="ts">
  // The project's audit entries, newest first, in the kit's audit table (the project endpoint has no filters).
  import { AuditTable } from '@webmcp-kit/ui';
  import { api } from '../lib/session.svelte';

  let { project }: { project: string } = $props();
</script>

<section class="stack" aria-labelledby="history-heading">
  <h2 id="history-heading">History</h2>
  <AuditTable client={api} path={`/projects/${encodeURIComponent(project)}/audit`} filters={false} pageSize={20} />
</section>
