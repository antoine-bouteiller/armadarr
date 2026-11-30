<script lang="ts">
  import type { Snippet } from 'svelte'

  interface PanelProps {
    actions?: Snippet
    children: Snippet
    title: string
  }

  const { actions, children, title }: PanelProps = $props()
  const titleId = $props.id()
</script>

<section aria-labelledby={titleId} class="panel">
  <div class="head">
    <h2 id={titleId}>{title}</h2>
    {#if actions}<div class="actions">{@render actions()}</div>{/if}
  </div>
  {@render children()}
</section>

<style>
  .panel {
    border: 1px solid var(--line);
    border-radius: var(--r-panel);
    background: var(--surface-1);
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    padding: var(--s-4) var(--s-5);
    border-bottom: 1px solid var(--line);
  }

  h2 {
    flex: 1;
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }

  .actions {
    display: flex;
    align-items: center;
    gap: var(--s-2);
  }
</style>
