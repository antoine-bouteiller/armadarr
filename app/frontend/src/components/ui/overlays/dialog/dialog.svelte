<script lang="ts">
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import Close from '@/components/ui/data-display/icons/close.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface DialogProps {
    children: Snippet
    /** Shows a close button in the header; Escape and a backdrop click close the dialog either way. */
    closeButton?: boolean
    closeLabel?: string
    footer?: Snippet
    open?: boolean
    title: string
  }

  let { children, closeButton = true, closeLabel = m.common_close(), footer, open = $bindable(false), title }: DialogProps = $props()

  const titleId = $props.id()
  let dialog: HTMLDialogElement | undefined = $state()

  $effect(() => {
    if (dialog === undefined) {
      return
    }
    if (open && !dialog.open) {
      dialog.showModal()
    } else if (!open && dialog.open) {
      dialog.close()
    }
  })

  const handleBackdropClick = (event: MouseEvent) => {
    if (event.target === dialog) {
      open = false
    }
  }
</script>

<dialog aria-labelledby={titleId} bind:this={dialog} onclick={handleBackdropClick} onclose={() => (open = false)}>
  <div class="head">
    <h2 id={titleId}>{title}</h2>
    {#if closeButton}
      <Button aria-label={closeLabel} onclick={() => (open = false)} size="icon" variant="ghost"><Close /></Button>
    {/if}
  </div>
  <div class="body">{@render children()}</div>
  {#if footer}<div class="foot">{@render footer()}</div>{/if}
</dialog>

<style>
  dialog {
    width: min(480px, calc(100vw - 32px));
    margin: auto;
    padding: 0;
    border: 0;
    border-radius: var(--r-modal);
    background: var(--surface-1);
    color: var(--text);
    box-shadow: var(--shadow-modal);
  }

  dialog[open] {
    animation: pop var(--dur) var(--ease-out);
  }

  dialog::backdrop {
    background: var(--scrim);
  }

  @keyframes pop {
    from {
      opacity: 0;
      transform: translateY(8px) scale(0.98);
    }
  }

  .head {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    padding: var(--s-5) var(--s-5) 0;
  }

  h2 {
    flex: 1;
    font: var(--t-title3);
    letter-spacing: var(--t-title3-track);
  }

  .body {
    display: grid;
    gap: var(--s-4);
    padding: var(--s-5);
  }

  .foot {
    display: flex;
    justify-content: flex-end;
    gap: var(--s-2);
    padding: 0 var(--s-5) var(--s-5);
  }

  @media (max-width: 640px) {
    dialog {
      width: 100vw;
      max-width: none;
      max-height: 90dvh;
      margin: auto 0 0;
      padding-bottom: env(safe-area-inset-bottom);
      border-radius: var(--r-modal) var(--r-modal) 0 0;
    }

    dialog[open] {
      animation-name: rise;
    }
  }

  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(24px);
    }
  }
</style>
