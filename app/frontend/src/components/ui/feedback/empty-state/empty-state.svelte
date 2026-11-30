<script lang="ts">
  import type { Snippet } from 'svelte'

  interface EmptyStateProps {
    action?: Snippet
    children?: Snippet
    icon?: Snippet
    size?: 'md' | 'lg'
    title: string
  }

  const { action, children, icon, size = 'md', title }: EmptyStateProps = $props()
</script>

<div class={['empty', size]}>
  {#if icon}<span class="icon">{@render icon()}</span>{/if}
  {#if size === 'lg'}<h1>{title}</h1>{:else}<h2>{title}</h2>{/if}
  {#if children}<p>{@render children()}</p>{/if}
  {@render action?.()}
</div>

<style>
  .empty {
    display: grid;
    justify-items: center;
    gap: var(--s-3);
    text-align: center;
  }

  .md {
    padding: var(--s-12) var(--s-4);
  }

  .lg {
    place-items: center;
    align-content: center;
    min-height: 50vh;
    color: var(--text-muted);
  }

  .icon {
    display: inline-flex;
    color: var(--text-faint);
    --owner-icon-size: 28px;
  }

  .lg .icon {
    --owner-icon-size: 36px;
  }

  h1 {
    font: var(--t-title2);
    letter-spacing: var(--t-title2-track);
    color: var(--text);
  }

  h2 {
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }

  p {
    max-width: 44ch;
    color: var(--text-muted);
  }
</style>
