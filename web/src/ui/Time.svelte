<script lang="ts">
  // A point in time: relative with the exact local time as a tooltip, exact, or time left.
  import { timeUntil } from '../lib/admin';
  import { relativeTime } from '../lib/browse';

  interface Props {
    iso: string;
    mode?: 'relative' | 'exact' | 'until';
  }
  let { iso, mode = 'relative' }: Props = $props();
  const exact = $derived(new Date(iso).toLocaleString());
</script>

<time datetime={iso} title={mode === 'exact' ? undefined : exact}
  >{mode === 'exact' ? exact : mode === 'until' ? timeUntil(iso) : relativeTime(iso)}</time
>
