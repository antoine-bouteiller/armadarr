<script lang="ts">
  import type { Snippet } from 'svelte'

  import Tooltip from '@/components/ui/overlays/tooltip/tooltip.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    children: Snippet
    formats: readonly { name: string; value: number }[]
    /** Unset when some formats could not be evaluated. */
    score: bigint | undefined
  }

  const { children, formats, score }: Props = $props()

  const sorted = $derived(formats.toSorted((first, second) => second.value - first.value || first.name.localeCompare(second.name)))
  const signed = (value: number) => (value > 0 ? `+${value}` : String(value))
</script>

<Tooltip {children}>
  {#snippet content()}
    {#if sorted.length > 0}
      <ul class="formats">
        {#each sorted as format, index (index)}
          <li>
            <span>{format.name}</span>
            <span class={['value', { negative: format.value < 0, zero: format.value === 0 }]}>{signed(format.value)}</span>
          </li>
        {/each}
      </ul>
    {:else if score !== undefined}
      <p>{m.library_score_no_formats()}</p>
    {/if}
    {#if score === undefined}
      <p class="note">{m.library_score_incomplete()}</p>
    {/if}
  {/snippet}
</Tooltip>

<style>
  .formats {
    display: grid;
    gap: var(--s-1);
  }

  li {
    display: flex;
    justify-content: space-between;
    gap: var(--s-4);
  }

  .value {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .negative {
    color: var(--fail);
  }

  .zero,
  .note {
    color: var(--text-faint);
  }

  .formats + .note {
    margin-top: var(--s-2);
  }
</style>
