<script lang="ts">
  // One-time secret: shown once, never stored beyond this panel.
  import type { Snippet } from 'svelte';
  import Button from './Button.svelte';
  import CopyButton from './CopyButton.svelte';
  import Icon from './Icon.svelte';

  interface Props {
    /** What the secret is, e.g. "New token <strong>server</strong>". */
    children: Snippet;
    secret: string;
    copyLabel: string;
    copyTitle?: string;
    ondone: () => void;
  }
  let { children, secret, copyLabel, copyTitle, ondone }: Props = $props();
</script>

<div class="secret" role="status">
  <p>{@render children()}</p>
  <code class="secret-value">{secret}</code>
  <p class="status status-warning"><Icon name="triangle-alert" /><strong class="warn">Shown only now. Copy it before you close this.</strong></p>
  <div class="row">
    <CopyButton text={secret} label={copyLabel} title={copyTitle} size="md" />
    <Button icon="check" onclick={ondone}>Done</Button>
  </div>
</div>
