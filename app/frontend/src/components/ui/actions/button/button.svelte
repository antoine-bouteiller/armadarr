<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLButtonAttributes } from 'svelte/elements'

  type ButtonProps = Pick<HTMLButtonAttributes, 'aria-label' | 'title'> & {
    children: Snippet
    size?: 'md' | 'sm' | 'icon'
    variant?: 'default' | 'primary' | 'danger' | 'ghost'
  } & (
      | { href: string; disabled?: never; external?: boolean; onclick?: never; type?: never }
      | ({ external?: never; href?: never } & Pick<HTMLButtonAttributes, 'disabled' | 'onclick' | 'type'>)
    )

  const { children, external = false, href, size = 'md', type = 'button', variant = 'default', ...rest }: ButtonProps = $props()
</script>

{#if href === undefined}
  <button {...rest} class={['button', size, variant]} {type}>{@render children()}</button>
{:else}
  <a
    aria-label={rest['aria-label']}
    class={['button', size, variant]}
    {href}
    rel={external ? 'noreferrer' : undefined}
    target={external ? '_blank' : undefined}
    title={rest.title}
  >
    {@render children()}
  </a>
{/if}

<style>
  .button {
    --owner-icon-size: 15px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--s-2);
    height: 36px;
    padding: 0 var(--s-4);
    border-radius: var(--r-btn);
    background: var(--surface-2);
    color: var(--text);
    font: var(--t-subhead);
    font-weight: 600;
    white-space: nowrap;
    transition:
      background-color var(--dur-fast),
      color var(--dur-fast),
      transform var(--dur-fast) var(--ease-out);
  }

  .button:not(:disabled):hover {
    background: var(--surface-3);
  }

  .button:not(:disabled):active {
    transform: scale(var(--press));
  }

  .button:disabled {
    opacity: 0.45;
  }

  .sm {
    height: 30px;
    padding: 0 var(--s-3);
  }

  .icon {
    --owner-icon-size: 18px;
    width: 36px;
    padding: 0;
  }

  .primary {
    background: var(--accent);
    color: var(--accent-ink);
  }

  .primary:not(:disabled):hover {
    background: var(--accent-hover);
  }

  .danger {
    background: var(--danger-fill);
    color: #fff;
  }

  .danger:not(:disabled):hover {
    background: var(--danger-hover);
  }

  .ghost {
    background: none;
    color: var(--text-muted);
  }

  .ghost:not(:disabled):hover {
    background: var(--surface-2);
    color: var(--text);
  }
</style>
