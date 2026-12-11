<script lang="ts">
  import type { DiscoverTitle } from '@/gen/armadarr/v1/requests_pb'

  import DiscoverPoster from './discover-poster.svelte'
  import Shelf from './shelf.svelte'

  interface Props {
    empty?: string
    heading: string
    titles: readonly DiscoverTitle[]
  }

  const { empty, heading, titles }: Props = $props()
</script>

{#if titles.length > 0 || empty !== undefined}
  <Shelf {heading}>
    {#if titles.length === 0}<p class="empty">{empty}</p>{/if}
    {#each titles as title (`${title.kind}:${title.tmdbId}`)}
      <DiscoverPoster {title} />
    {/each}
  </Shelf>
{/if}

<style>
  .empty {
    grid-column: 1 / -1;
    color: var(--text-muted);
    font: var(--t-subhead);
  }
</style>
