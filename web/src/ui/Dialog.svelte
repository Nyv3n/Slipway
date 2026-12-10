<script lang="ts">
  // Modal dialog on the native <dialog>: the browser traps focus, Escape closes it and focus returns
  // to the control that opened it. The dialog itself is solid; only its backdrop is glass.
  import { onDestroy, type Snippet } from 'svelte';
  import Icon from './Icon.svelte';

  interface Props {
    open: boolean;
    title: string;
    children: Snippet;
    /** Buttons, right-aligned. */
    actions: Snippet;
    onclose: () => void;
  }
  let { open, title, children, actions, onclose }: Props = $props();

  const id = $props.id();
  let el: HTMLDialogElement | undefined = $state();

  // The control that opened the dialog gets the focus back, also when the dialog is removed
  // from the page without being closed first.
  let opener: HTMLElement | null = null;
  onDestroy(() => {
    if (opener?.isConnected) opener.focus();
  });

  $effect(() => {
    if (!el) return;
    if (open && !el.open) {
      opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      // jsdom has no showModal; the attribute keeps the content reachable in tests.
      if (typeof el.showModal === 'function') el.showModal();
      else el.setAttribute('open', '');
      // The safe choice is focused, so a stray Enter never confirms.
      el.querySelector<HTMLElement>('[data-autofocus]')?.focus();
    } else if (!open && el.open) {
      if (typeof el.close === 'function') el.close();
      else el.removeAttribute('open');
    }
  });
</script>

<dialog
  bind:this={el}
  class="dialog"
  aria-labelledby="{id}-title"
  onclose={onclose}
  oncancel={(e) => {
    e.preventDefault();
    onclose();
  }}
>
  <div class="stack">
    <div class="spread">
      <h2 id="{id}-title">{title}</h2>
      <button type="button" class="btn btn-icon" onclick={onclose}><Icon name="x" /><span class="sr-only">Close</span></button>
    </div>
    <div class="stack-sm">{@render children()}</div>
    <div class="form-actions">{@render actions()}</div>
  </div>
</dialog>
