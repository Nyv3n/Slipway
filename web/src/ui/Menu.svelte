<script lang="ts">
  // A menu that opens on click, never on hover (design-guide.md section 5.1). It closes on Escape,
  // on a click outside and when an item is chosen, and returns focus to its button.
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import type { IconName } from './icons';

  interface Props {
    label: string;
    icon: IconName;
    /** Custom content of the trigger instead of icon and label. */
    trigger?: Snippet;
    /** Class of the trigger button. */
    triggerClass?: string;
    align?: 'left' | 'right';
    current?: boolean;
    disabled?: boolean;
    /** Tooltip of the trigger. */
    title?: string;
    children: Snippet<[() => void]>;
  }
  let { label, icon, trigger, triggerClass = 'btn', align = 'left', current = false, disabled = false, title, children }: Props = $props();

  const id = $props.id();
  let open = $state(false);
  let root: HTMLElement | undefined = $state();
  let button: HTMLButtonElement | undefined = $state();

  function close(refocus = true) {
    if (!open) return;
    open = false;
    if (refocus) button?.focus();
  }

  $effect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      if (root && !root.contains(e.target as Node)) close(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    document.addEventListener('pointerdown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  });
</script>

<div class="menu" bind:this={root}>
  <button
    bind:this={button}
    type="button"
    class={triggerClass}
    aria-expanded={open}
    aria-controls={open ? id : undefined}
    aria-current={current ? 'page' : undefined}
    {disabled}
    {title}
    onclick={() => (open = !open)}
  >
    {#if trigger}{@render trigger()}{:else}<Icon name={icon} size={triggerClass === 'btn' || triggerClass.includes('btn-sm') ? 16 : 18} /><span>{label}</span>{/if}
    <Icon name="chevron-down" />
  </button>
  {#if open}
    <div class="menu-pop" {id} data-align={align}>
      {@render children(() => close())}
    </div>
  {/if}
</div>
