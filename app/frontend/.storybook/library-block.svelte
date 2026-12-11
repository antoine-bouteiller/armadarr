<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Movie from '@/features/library/movie.svelte'
  import Series from '@/features/library/series.svelte'
  import type { LibraryParts } from '@/features/library/title-parts'
  import type { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
  import type { LibraryService } from '@/gen/armadarr/v1/library_pb'
  import type { ProfileService } from '@/gen/armadarr/v1/profiles_pb'

  interface Props {
    client: Client<typeof LibraryService>
    grabbing: Client<typeof GrabbingService>
    id: number
    kind: 'movie' | 'series'
    ondeleted: () => void
    profiles: Client<typeof ProfileService>
  }

  const { client, grabbing, id, kind, ondeleted, profiles }: Props = $props()
</script>

<!-- The library block without a title page around it, to exercise what it alone does. -->
{#snippet layout(parts: LibraryParts)}
  <header>{@render parts.actions()}</header>
  {@render parts.issues()}
  {@render parts.main()}
  {@render parts.settings()}
{/snippet}

{#if kind === 'movie'}
  <Movie {client} {grabbing} {id} {ondeleted} {profiles}>
    {#snippet children(parts)}{@render layout(parts)}{/snippet}
  </Movie>
{:else}
  <Series {client} {grabbing} {id} {ondeleted} {profiles}>
    {#snippet children(parts)}{@render layout(parts)}{/snippet}
  </Series>
{/if}

<style>
  header {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s-2);
    margin-bottom: var(--s-4);
  }
</style>
