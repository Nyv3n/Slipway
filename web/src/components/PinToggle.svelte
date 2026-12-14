<script lang="ts">
  // Pins a project to the top of the signed-in person's own project list, or unpins it. The accessible
  // name says what a press does ("Pin homes-plus"); aria-pressed says whether it is pinned now.
  import { Button } from '@webmcp-kit/ui';
  import { errorText } from '@webmcp-kit/ui/lib/api';
  import { toast } from '@webmcp-kit/ui/lib/toast.svelte';
  import { pinPath } from '../lib/projects';
  import { api } from '../lib/session.svelte';

  interface Props {
    project: string;
    pinned: boolean;
    /** Only the icon shows (cards); otherwise the word "Pin" / "Unpin" shows too. */
    compact?: boolean;
    /** Called after the server accepted the change. */
    onchange?: (pinned: boolean) => void;
  }
  let { project, pinned, compact = false, onchange }: Props = $props();
  let busy = $state(false);

  async function toggle(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    busy = true;
    try {
      if (pinned) await api.del(pinPath(project));
      else await api.put(pinPath(project));
      onchange?.(!pinned);
    } catch (err) {
      toast(errorText(err), 'error');
    } finally {
      busy = false;
    }
  }
</script>

<Button
  icon={pinned ? 'pin-off' : 'pin'}
  size="sm"
  iconOnly={compact}
  disabled={busy}
  aria-label={`${pinned ? 'Unpin' : 'Pin'} ${project}`}
  aria-pressed={pinned ? 'true' : 'false'}
  title={pinned ? 'Unpin from the top of your project list' : 'Pin to the top of your project list'}
  onclick={toggle}
>
  {pinned ? 'Unpin' : 'Pin'}
</Button>
