<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import type { LibraryService, MovieSummary } from '@/gen/armadarr/v1/library_pb'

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
    <PosterCard
      badge={movie.missing ? { label: 'Missing', tone: 'fail' } : undefined}
      href="/movies/{movie.id}"
      meta={movie.year > 0 ? String(movie.year) : undefined}
      src={posterUrl(movie.posterPath)}
      title={movie.title}
    >
      {#snippet icon()}<Alert />{/snippet}
    </PosterCard>
  {/each}
</BrowseFrame>
