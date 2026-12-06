<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import { LibraryAvailability } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, MovieSummary } from '@/gen/armadarr/v1/library_pb'

  import { availability } from './availability'
  import BrowseFrame from './browse-frame.svelte'
  import { connectMessage } from './connect-message'
  import { posterUrl } from './poster'

  interface Props {
    client: Client<typeof LibraryService>
  }

  type Filter = 'all' | 'missing'

  const { client }: Props = $props()

  let listed = $state.raw<readonly MovieSummary[]>()
  let failure = $state<string>()
  let filter = $state<Filter>('all')

  const load = async () => {
    failure = undefined
    try {
      const { movies } = await client.listMovies({})
      listed = movies
    } catch (error) {
      failure = connectMessage(error)
    }
  }

  $effect(() => {
    void load()
  })

  const missing = $derived(listed?.filter((movie) => movie.missing))
  const shown = $derived(filter === 'missing' ? missing : listed)

  const movieAvailability = (movie: MovieSummary) => {
    if (movie.hasFile) {
      return LibraryAvailability.AVAILABLE
    }
    return movie.missing ? LibraryAvailability.MISSING : LibraryAvailability.UPCOMING
  }
</script>

<svelte:head><title>Movies · Armadarr</title></svelte:head>

<BrowseFrame
  empty={filter === 'missing'
    ? { text: 'Every available movie has a file.', title: 'Nothing is missing' }
    : { text: 'The scan adds the movie folders of your root folders.', title: 'No movies yet' }}
  {failure}
  filters={[
    { count: listed?.length, label: 'All', value: 'all' },
    { count: missing?.length, label: 'Missing', value: 'missing' },
  ]}
  loading={listed === undefined}
  onretry={load}
  shown={shown?.length ?? 0}
  title="Movies"
  bind:filter
>
  {#each shown ?? [] as movie (movie.id)}
    {@const state = movieAvailability(movie)}
    {@const presentation = availability(state)}
    <PosterCard
      badge={{ label: presentation.label, tone: presentation.badge }}
      href="/movies/{movie.id}"
      meta={movie.year > 0 ? String(movie.year) : undefined}
      src={posterUrl(movie.posterPath)}
      title={movie.title}
    >
      {#snippet icon()}
        {#if state === LibraryAvailability.AVAILABLE}
          <Check />
        {:else if state === LibraryAvailability.UPCOMING}
          <Clock />
        {:else}
          <Alert />
        {/if}
      {/snippet}
    </PosterCard>
  {/each}
</BrowseFrame>
