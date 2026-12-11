<script lang="ts">
  import type { Snippet } from 'svelte'

  import Button from '@/components/ui/actions/button/button.svelte'
  import ChevronRight from '@/components/ui/data-display/icons/chevron-right.svelte'
  import Search from '@/components/ui/data-display/icons/search.svelte'
  import Banner from '@/components/ui/feedback/banner/banner.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'
  import { m } from '@/lib/paraglide/messages'

  interface Props {
    /** The screen the title belongs to, such as "Movies". */
    back: { href: '/movies' | '/series'; label: string }
    children: Snippet
    /** Why the title could not be read. */
    failure?: string
    /** The title is not in the library, as when it was deleted. */
    gone: boolean
    loading: boolean
    onretry: () => void
  }

  const { back, children, failure, gone, loading, onretry }: Props = $props()
</script>

<div class="page">
  <a class="back" href={back.href}><ChevronRight size="sm" />{back.label}</a>
  {#if gone}
    <EmptyState title={m.library_not_in_library()}>
      {#snippet icon()}<Search />{/snippet}
      {m.library_may_be_deleted()}
    </EmptyState>
  {:else if failure !== undefined}
    <div class="failure">
      <Banner>
        <p><b>{m.library_title_unreadable()}</b></p>
        <p>{failure}</p>
      </Banner>
      <span class="retry"><Button onclick={onretry}>{m.library_try_again()}</Button></span>
    </div>
  {:else if loading}
    <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
  {:else}
    {@render children()}
  {/if}
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s-5);
    min-width: 0;
    padding-bottom: var(--s-12);
  }

  .back {
    display: inline-flex;
    align-items: center;
    justify-self: start;
    gap: var(--s-1);
    color: var(--text-muted);
    font: var(--t-subhead);
  }

  .back:hover {
    color: var(--text);
  }

  .back :global(svg) {
    transform: rotate(180deg);
  }

  .failure,
  .loading {
    display: grid;
    gap: var(--s-3);
  }

  .retry {
    justify-self: start;
  }
</style>
