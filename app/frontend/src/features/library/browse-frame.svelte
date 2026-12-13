<script lang="ts" generics="Filter extends string">
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import FilterPills from '@/components/ui/actions/filter-pills/filter-pills.svelte'
  import Add from '@/components/ui/data-display/icons/add.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    /** Opens Discover, where a title is added. */
    add: string
    /** The grid of posters. */
    children: Snippet
    /** What an empty grid says. */
    empty: { text: string; title: string }
    /** Why the titles could not be listed. */
    failure?: string
    filter: Filter
    /** Each filter with the number of titles it holds. `undefined` counts mean the list is not loaded. */
    filters: readonly { count?: number; label: string; value: Filter }[]
    loading: boolean
    onretry: () => void
    /** How many titles the filter shows. */
    shown: number
    title: string
  }

  let { add, children, empty, failure, filter = $bindable(), filters, loading, onretry, shown, title }: Props = $props()
</script>

<div class="page">
  <header class="head">
    <h1>{title}</h1>
    {#if !loading && failure === undefined}
      <div class="filters"><FilterPills aria-label={m.library_filter_show()} options={filters} bind:value={filter} /></div>
    {/if}
    <span class="add">
      <Button href="/discover" variant="primary"><Add size="sm" />{add}</Button>
    </span>
  </header>

  {#if failure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.library_list_failed({ title })}</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button onclick={onretry}>{m.library_try_again()}</Button></span>
    </div>
  {:else if loading}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else if shown === 0}
    <EmptyState title={empty.title}>
      {#snippet icon()}<Check />{/snippet}
      {empty.text}
    </EmptyState>
  {:else}
    <div class="grid">{@render children()}</div>
  {/if}
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s-4);
  }

  h1 {
    font: var(--t-title1);
    letter-spacing: var(--t-title1-track);
  }

  .add {
    margin-left: auto;
  }

  .grid {
    display: grid;
    gap: var(--s-6) var(--s-4);
    grid-template-columns: repeat(auto-fill, minmax(148px, 1fr));
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }

  @media (max-width: 860px) {
    h1 {
      font: var(--t-title2);
      letter-spacing: var(--t-title2-track);
    }

    .filters {
      min-width: 0;
      flex-basis: 100%;
      order: 1;
    }
  }

  @media (max-width: 640px) {
    .grid {
      gap: var(--s-5) var(--s-3);
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
</style>
