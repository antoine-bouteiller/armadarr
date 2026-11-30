<script lang="ts">
  import type { Snippet } from 'svelte'

  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'

  const { children, href }: { children: Snippet; href: string } = $props()
</script>

<a class="link" {href}>{@render children()}<ChevronRight size="sm" /></a>

<style>
  .link {
    display: inline-flex;
    align-items: center;
    gap: var(--s-1);
    color: var(--accent-text);
    font: var(--t-subhead);
    font-weight: 600;
  }

  .link:hover {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
</style>
