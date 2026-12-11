<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLAttributes } from 'svelte/elements'

  import Button from '@/components/ui/actions/button/button.svelte'
  import { m } from '@/lib/paraglide/messages'

  /** Fixed at the bottom of the content area, offset by the shell insets if present. */
  type ActionBarProps = Pick<HTMLAttributes<HTMLDivElement>, 'aria-label'> & {
    children: Snippet
    dismissLabel?: string
    label: Snippet | string
    onDismiss?: () => void
    visible?: boolean
  }

  const { 'aria-label': ariaLabel, children, dismissLabel = m.ui_action_bar_clear(), label, onDismiss, visible = false }: ActionBarProps = $props()
</script>

<div aria-hidden={visible ? undefined : true} aria-label={ariaLabel} class={['actionbar', { hidden: !visible }]} inert={!visible} role="toolbar">
  <span class="count"
    >{#if typeof label === 'string'}{label}{:else}{@render label()}{/if}</span
  >
  <span aria-orientation="vertical" class="sep" role="separator"></span>
  <div class="actions">{@render children()}</div>
  {#if onDismiss}
    <div class="dismiss"><Button onclick={onDismiss} size="sm" variant="ghost">{dismissLabel}</Button></div>
  {/if}
</div>

<style>
  .actionbar {
    position: fixed;
    left: calc(50% + var(--shell-sidebar-width, 0px) / 2);
    bottom: calc(var(--shell-bottom-inset, 0px) + var(--s-6));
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
    transform: translate(-50%, calc(100% + var(--shell-bottom-inset, 0px) + var(--s-8)));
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

  .actions {
    display: flex;
    align-items: center;
    gap: var(--s-2);
  }

  @media (max-width: 860px) {
    .actionbar {
      bottom: calc(var(--shell-bottom-inset, 0px) + var(--s-3));
    }
  }

  @media (max-width: 640px) {
    .actionbar {
      right: var(--s-3);
      left: var(--s-3);
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      transform: none;
    }

    .hidden {
      transform: translateY(calc(100% + var(--shell-bottom-inset, 0px) + var(--s-8)));
    }

    .dismiss {
      grid-area: 1 / 2;
    }

    .sep {
      display: none;
    }

    .actions {
      grid-column: 1 / -1;
      display: grid;
      grid-auto-flow: column;
      grid-auto-columns: minmax(0, 1fr);
    }
  }
</style>
