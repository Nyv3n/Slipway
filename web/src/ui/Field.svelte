<script lang="ts">
  // A labelled form field: visible label, one-line help under the control, error tied to it.
  import type { Snippet } from 'svelte';

  interface Props {
    label: string;
    help?: string;
    error?: string;
    /** Receives the id for the control and the ids that describe it. */
    children: Snippet<[{ id: string; describedby: string | undefined; invalid: 'true' | undefined }]>;
  }
  let { label, help, error, children }: Props = $props();
  const id = $props.id();
  const describedby = $derived([help ? `${id}-help` : '', error ? `${id}-error` : ''].filter(Boolean).join(' ') || undefined);
</script>

<div class="field">
  <label class="field-label" for={id}>{label}</label>
  {@render children({ id, describedby, invalid: error ? 'true' : undefined })}
  {#if help}<span class="field-help" id="{id}-help">{help}</span>{/if}
  {#if error}<span class="field-error" id="{id}-error" role="alert">{error}</span>{/if}
</div>
