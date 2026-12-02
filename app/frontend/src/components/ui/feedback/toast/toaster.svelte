<script lang="ts">
  import { toasts } from './toasts.svelte'
</script>

<div aria-live="polite" class="toasts">
  {#each toasts as toast (toast.id)}
    <div class={['toast', toast.kind]}>{toast.text}</div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    top: calc(var(--shell-top-inset, 0px) + var(--s-3));
    right: var(--s-5);
    z-index: var(--z-toast);
    display: grid;
    gap: var(--s-2);
  }

  .toast {
    display: flex;
    align-items: center;
    gap: var(--s-3);
    padding: var(--s-3) var(--s-4);
    border-radius: var(--r-btn);
    background: var(--text);
    color: var(--bg);
    box-shadow: var(--shadow-lift);
    font: var(--t-subhead);
    animation: pop var(--dur) var(--ease-out);
  }

  .error {
    background: var(--danger-fill);
    color: #fff;
  }

  @media (max-width: 860px) {
    .toasts {
      inset: auto var(--s-3) calc(var(--shell-bottom-inset, 0px) + var(--s-3));
    }

    .toast {
      overflow-wrap: anywhere;
    }
  }

  @keyframes pop {
    from {
      opacity: 0;
      transform: translateY(8px) scale(0.98);
    }
  }
</style>
