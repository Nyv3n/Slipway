<script lang="ts">
  import { dismiss, toasts } from '../lib/toast.svelte';
  import Icon from './Icon.svelte';
</script>

<div class="toasts">
  {#each toasts.items as t (t.id)}
    <div class="toast status status-{t.kind}" role={t.kind === 'error' ? 'alert' : 'status'}>
      <Icon name={t.kind === 'error' ? 'circle-alert' : 'circle-check'} />
      <span class="grow">{t.text}</span>
      {#if t.kind === 'error'}
        <button type="button" class="btn btn-icon" onclick={() => dismiss(t.id)}><Icon name="x" /><span class="sr-only">Dismiss</span></button>
      {/if}
    </div>
  {/each}
</div>
