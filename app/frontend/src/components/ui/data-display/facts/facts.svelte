<script lang="ts">
  import type { Snippet } from 'svelte'

  interface FactsProps {
    children: Snippet
    columns?: number
    /** Pads the list to sit directly inside a panel. */
    inset?: boolean
  }

  const { children, columns = 3, inset = false }: FactsProps = $props()
</script>

<dl class={['facts', { inset }]} style:--columns={columns} style:--phone-columns={Math.min(columns, 2)}>{@render children()}</dl>

<style>
  .facts {
    display: grid;
    grid-template-columns: repeat(var(--columns), minmax(0, 1fr));
    gap: var(--s-4);
  }

  .inset {
    padding: var(--s-4) var(--s-5);
  }

  @media (max-width: 640px) {
    .facts {
      grid-template-columns: repeat(var(--phone-columns), minmax(0, 1fr));
    }
  }
</style>
