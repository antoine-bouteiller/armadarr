<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLAttributes } from 'svelte/elements'

  /**
   * Fixed at the bottom centre of the content area: the shell sets `--shell-sidebar-width` on :root
   * (defaults to 0px) and the bar is offset by half of it.
   */
  type ActionBarProps = Pick<HTMLAttributes<HTMLDivElement>, 'aria-label'> & {
    children: Snippet
    label: Snippet | string
    visible?: boolean
  }

  const { 'aria-label': ariaLabel, children, label, visible = false }: ActionBarProps = $props()
</script>

<div aria-hidden={visible ? undefined : true} aria-label={ariaLabel} class={['actionbar', { hidden: !visible }]} inert={!visible} role="toolbar">
  <span class="count"
    >{#if typeof label === 'string'}{label}{:else}{@render label()}{/if}</span
  >
  <span aria-orientation="vertical" class="sep" role="separator"></span>
  {@render children()}
</div>

<style>
  .actionbar {
    position: fixed;
    left: calc(50% + var(--shell-sidebar-width, 0px) / 2);
    bottom: var(--s-6);
    z-index: var(--z-actionbar);
    display: flex;
    align-items: center;
    gap: var(--s-2);
    padding: var(--s-2) var(--s-2) var(--s-2) var(--s-4);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-panel);
    background: var(--surface-1);
    box-shadow: var(--shadow-modal);
    transform: translate(-50%, 0);
    transition:
      transform var(--dur) var(--ease-out),
      opacity var(--dur) var(--ease-out);
  }

  .hidden {
    transform: translate(-50%, calc(100% + var(--s-8)));
    opacity: 0;
    pointer-events: none;
    transition-timing-function: var(--ease-in);
    transition-duration: var(--dur-fast);
  }

  .count {
    margin-right: var(--s-2);
    font: var(--t-subhead);
    font-weight: 600;
  }

  .sep {
    width: 1px;
    height: 20px;
    margin: 0 var(--s-1);
    background: var(--line-strong);
  }
</style>
