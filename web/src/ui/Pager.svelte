<script lang="ts">
  // "Older …" appends the next page while the API returns a cursor.
  import Button from './Button.svelte';

  interface Props {
    /** What is loaded, e.g. "versions" gives "Older versions". */
    what: string;
    busy?: boolean;
    onclick: () => void;
  }
  let { what, busy = false, onclick }: Props = $props();
</script>

<div class="row"><Button icon="chevron-down" disabled={busy} {onclick}>{busy ? 'Loading…' : `Older ${what}`}</Button></div>
