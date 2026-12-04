<script lang="ts">
  import type { Snippet } from 'svelte'

  const { children }: { children: Snippet } = $props()
</script>

<span class="tag">{@render children()}</span>

<style>
  .tag {
    display: inline-block;
    max-width: 100%;
    height: 20px;
    overflow: hidden;
    padding: 0 7px;
    border-radius: var(--r-sm);
    background: var(--surface-3);
    color: var(--text-muted);
    font: var(--t-caption);
    line-height: 20px;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
</style>
