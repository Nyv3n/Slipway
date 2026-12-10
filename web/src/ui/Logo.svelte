<script lang="ts">
  // The logo mark: a package cube, drawn by hand in the icon style (design-guide.md section 9.1).
  let { size = 24 }: { size?: number } = $props();
</script>

<svg
  class="icon logo"
  viewBox="0 0 24 24"
  width={size}
  height={size}
  fill="none"
  stroke="currentColor"
  stroke-width="1.75"
  stroke-linecap="round"
  stroke-linejoin="round"
  aria-hidden="true"
>
  <path d="M12 3 20 7.5v9L12 21l-8-4.5v-9z" />
  <path d="M12 12 20 7.5" />
  <path d="M12 12 4 7.5" />
  <path d="M12 12v9" />
</svg>

<style>
  .logo {
    color: var(--accent-text);
  }
</style>
