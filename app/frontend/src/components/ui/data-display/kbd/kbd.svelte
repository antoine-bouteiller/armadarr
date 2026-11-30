<script lang="ts">
  import type { Snippet } from 'svelte'

  const { children }: { children: Snippet } = $props()
</script>

<kbd class="kbd">{@render children()}</kbd>

<style>
  .kbd {
    font: var(--t-caption);
    letter-spacing: var(--t-caption-track);
    padding: 2px 6px;
    border-radius: 5px;
    border: 1px solid var(--line-strong);
    color: var(--text-faint);
  }
</style>
