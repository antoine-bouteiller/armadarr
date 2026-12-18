<script module lang="ts">
  const periods = ['1', '7', '30', '90'] as const
  export type Period = (typeof periods)[number]
</script>

<script lang="ts">
  import SegmentedControl from '@/components/ui/actions/segmented-control/segmented-control.svelte'
  import { m } from '@/lib/paraglide/messages'

  let { value = $bindable() }: { value: Period } = $props()
  const options = $derived(periods.map((period) => ({ label: m.sources_period_days({ count: Number(period) }), value: period })))
</script>

<div class="period">
  <span>{m.sources_period()}</span>
  <SegmentedControl aria-label={m.sources_period()} {options} bind:value />
</div>

<style>
  .period {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-2) var(--s-3);
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  .period :global(.group) {
    width: min(100%, 280px);
  }
</style>
