<script lang="ts">
  import type { Snippet } from 'svelte'

  import Search from '@/components/ui/data-display/icons/search.svelte'
  import EmptyState from '@/components/ui/feedback/empty-state/empty-state.svelte'
  import LoadFailure from '@/components/ui/feedback/load-failure/load-failure.svelte'
  import Skeleton from '@/components/ui/feedback/skeleton/skeleton.svelte'

  interface Props {
    children?: Snippet
    /** Why the title could not be read. */
    failure?: string
    /** What to say when the title does not exist, such as after it was deleted. */
    gone?: { text: string; title: string }
    keepContent?: boolean
    loading: boolean
    onretry: () => void
    /** The sentence above the failure. */
    unreadable: string
  }

  const { children, failure, gone, keepContent = false, loading, onretry, unreadable }: Props = $props()
</script>

{#if gone !== undefined}
  <EmptyState title={gone.title}>
    {#snippet icon()}<Search />{/snippet}
    {gone.text}
  </EmptyState>
{:else if failure !== undefined}
  <LoadFailure detail={failure} {onretry} title={unreadable} />
{:else if loading}
  <div aria-busy="true" class="loading"><Skeleton width="40%" /><Skeleton width="70%" /></div>
{/if}
{#if gone === undefined && !loading && (failure === undefined || keepContent)}
  {@render children?.()}
{/if}

<style>
  .loading {
    display: grid;
    gap: var(--s-3);
  }
</style>
