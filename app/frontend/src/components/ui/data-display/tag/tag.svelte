<script lang="ts">
  import type { Snippet } from 'svelte'

  const { children }: { children: Snippet } = $props()
</script>

<span class="tag">{@render children()}</span>

<style>
  .tag {
    display: inline-flex;
    align-items: center;
    height: 20px;
    padding: 0 7px;
    border-radius: var(--r-sm);
    background: var(--surface-3);
    color: var(--text-muted);
    font: var(--t-caption);
  }
</style>
