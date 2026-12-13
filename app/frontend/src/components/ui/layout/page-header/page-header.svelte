<script lang="ts">
  import type { Snippet } from 'svelte'

  import PageTitle from '@/components/ui/layout/page-title/page-title.svelte'

  interface PageHeaderProps {
    actions?: Snippet
    children?: Snippet
    lede?: string
    title: string
  }

  const { actions, children, lede, title }: PageHeaderProps = $props()
</script>

<header class="head">
  <div>
    <PageTitle>{title}</PageTitle>
    {#if lede !== undefined}<p class="lede">{lede}</p>{/if}
  </div>
  {@render children?.()}
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</header>

<style>
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-4);
  }

  .lede {
    margin-top: var(--s-1);
    color: var(--text-muted);
  }

  .actions {
    margin-left: auto;
  }
</style>
