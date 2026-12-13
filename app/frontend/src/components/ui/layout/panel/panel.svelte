<script lang="ts">
  import type { Snippet } from 'svelte'

  interface PanelProps {
    actions?: Snippet
    /** Names a panel that has no title. */
    'aria-label'?: string
    children: Snippet
    description?: string
    /** Without a title, the panel is a bare surface with no header. */
    title?: string
  }

  const { actions, 'aria-label': ariaLabel, children, description, title }: PanelProps = $props()
  const titleId = $props.id()
</script>

<section aria-label={ariaLabel} aria-labelledby={title === undefined ? undefined : titleId} class="panel">
  {#if title !== undefined}
    <div class="head">
      <div class="heading">
        <h2 id={titleId}>{title}</h2>
        {#if description !== undefined}<p class="description">{description}</p>{/if}
      </div>
      {#if actions}<div class="actions">{@render actions()}</div>{/if}
    </div>
  {/if}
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

  .heading {
    flex: 1;
    min-width: 0;
  }

  h2 {
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }

  .description {
    margin-top: var(--s-1);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .actions {
    display: flex;
    align-items: center;
    gap: var(--s-2);
  }
</style>
