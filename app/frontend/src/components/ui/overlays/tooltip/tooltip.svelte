<script lang="ts">
  import type { Snippet } from 'svelte'

  interface TooltipProps {
    /** The trigger's content. */
    children: Snippet
    content: Snippet
  }

  const { children, content }: TooltipProps = $props()

  const id = $props.id()
  let tip: HTMLElement | undefined = $state()

  // A mouse shows the tip on hover. Touch and keyboard show it through the trigger's popovertarget,
  // And light dismiss hides it.
  const hover = (event: PointerEvent, show: boolean) => {
    if (event.pointerType !== 'mouse' || tip === undefined || tip.matches(':popover-open') === show) {
      return
    }
    if (show) {
      tip.showPopover()
    } else {
      tip.hidePopover()
    }
  }
</script>

<button
  aria-describedby={id}
  class="trigger"
  onpointerenter={(event) => hover(event, true)}
  onpointerleave={(event) => hover(event, false)}
  popovertarget={id}
  popovertargetaction="show"
  style:anchor-name="--{id}"
  type="button"
>
  {@render children()}
</button>
<div bind:this={tip} class="tip" {id} popover="auto" role="tooltip" style:position-anchor="--{id}">
  {@render content()}
</div>

<style>
  .trigger {
    cursor: help;
    text-decoration: underline dotted var(--text-faint);
    text-underline-offset: 3px;
  }

  .tip {
    inset: auto;
    margin: var(--s-1) 0;
    position-area: block-start;
    position-try-fallbacks: flip-block;
    max-width: min(320px, calc(100vw - 2 * var(--s-3)));
    padding: var(--s-2) var(--s-3);
    border: 1px solid var(--line-strong);
    border-radius: var(--r-btn);
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-modal);
    font: var(--t-footnote);
    text-align: start;
  }
</style>
