<script lang="ts">
  // Renders the pending confirmation (lib/confirm.svelte.ts). Mounted once in the app shell.
  import { answer, confirmation, questionParts } from '../lib/confirm.svelte';
  import Button from './Button.svelte';
  import Dialog from './Dialog.svelte';
  import Icon from './Icon.svelte';

  const p = $derived(confirmation.pending);
  const parts = $derived(p ? questionParts(p.question) : ['', '']);
  const severity = $derived(p?.severity ?? 'danger');
</script>

{#if p}
  <Dialog open title={p.title} onclose={() => answer(false)}>
    <p>{parts[0]}<strong>{p.object}</strong>{parts[1]}</p>
    {#if p.consequence}
      {#if severity === 'none'}
        <p>{p.consequence}</p>
      {:else}
        <p class="status status-{severity === 'danger' ? 'error' : 'warning'}">
          <Icon name={severity === 'danger' ? 'circle-alert' : 'triangle-alert'} />
          <strong class={severity === 'danger' ? 'danger' : 'warn'}>{p.consequence}</strong>
        </p>
      {/if}
    {/if}
    {#snippet actions()}
      <Button icon="x" data-autofocus onclick={() => answer(false)}>Cancel</Button>
      <Button icon={p.icon} variant={severity === 'danger' ? 'danger-solid' : 'primary'} onclick={() => answer(true)}>{p.confirm}</Button>
    {/snippet}
  </Dialog>
{/if}
