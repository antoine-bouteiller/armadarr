<script lang="ts">
  import type { Snippet } from 'svelte'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'

  const { children }: { children: Snippet } = $props()
</script>

<div class="banner" role="status">
  <span class="icon"><Alert size="sm" /></span>
  <div class="content">{@render children()}</div>
</div>

<style>
  .banner {
    display: flex;
    align-items: flex-start;
    gap: var(--s-3);
    padding: var(--s-3) var(--s-4);
    border-radius: var(--r-card);
    background: var(--wait-soft);
    font: var(--t-subhead);
    font-weight: 400;
  }

  .icon {
    display: inline-flex;
    margin-top: 1px;
    color: var(--wait);
  }

  .content :global(b),
  .content :global(strong) {
    font-weight: 600;
  }

  .content :global(p + p) {
    margin-top: 2px;
    color: var(--text-muted);
  }
</style>
