<script lang="ts">
  // The one icon component (design-guide.md section 9): outline, 24 x 24 grid, 1.75px stroke.
  import { icons, type IconName, type Shape } from './icons';

  interface Props {
    name: IconName;
    /** 16 in buttons and tables, 18 in navigation and tabs, 20 in page heads and empty states. */
    size?: 16 | 18 | 20 | 24;
    /** Only for an icon that stands alone; next to a word the icon is decorative. */
    label?: string;
  }
  let { name, size = 16, label }: Props = $props();
  const shapes = $derived<readonly Shape[]>(icons[name]);
</script>

<svg
  class="icon"
  viewBox="0 0 24 24"
  width={size}
  height={size}
  fill="none"
  stroke="currentColor"
  stroke-width="1.75"
  stroke-linecap="round"
  stroke-linejoin="round"
  role={label ? 'img' : undefined}
  aria-label={label}
  aria-hidden={label ? undefined : 'true'}
  data-icon={name}
>
  {#each shapes as [tag, a], i (i)}
    {#if tag === 'path'}<path d={a.d} />
    {:else if tag === 'circle'}<circle cx={a.cx} cy={a.cy} r={a.r} />
    {:else if tag === 'rect'}<rect x={a.x} y={a.y} width={a.width} height={a.height} rx={a.rx} ry={a.ry} />
    {:else if tag === 'line'}<line x1={a.x1} y1={a.y1} x2={a.x2} y2={a.y2} />
    {:else if tag === 'polyline'}<polyline points={a.points} />
    {:else if tag === 'polygon'}<polygon points={a.points} />
    {:else if tag === 'ellipse'}<ellipse cx={a.cx} cy={a.cy} rx={a.rx} ry={a.ry} />
    {/if}
  {/each}
</svg>
