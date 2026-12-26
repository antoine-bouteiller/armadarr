<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import Alert from '@/components/ui/data-display/icons/alert.svelte'
  import Check from '@/components/ui/data-display/icons/check.svelte'
  import Clock from '@/components/ui/data-display/icons/clock.svelte'
  import PosterCard from '@/components/ui/data-display/poster-card/poster-card.svelte'
  import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import type { LibraryService, MovieSummary } from '@/gen/armadarr/v1/library_pb'
  import { connectMessage } from '@/lib/i18n/error-message'
  import { m } from '@/lib/paraglide/messages'

  import { availability } from './availability'
  import BrowseFrame from './browse-frame.svelte'
  import { posterUrl } from './poster'
  import { titleHref } from './title-id'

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

<svelte:head>
  <title>{m.library_page_title({ title: m.library_movies() })}</title>
</svelte:head>

<BrowseFrame
  add={m.discover_add_movie()}
  empty={
    filter === 'missing'
      ? { text: m.library_all_available_have_file(), title: m.library_nothing_missing() }
      : { text: m.library_movies_empty_text(), title: m.library_no_movies_yet() }
  }
  {failure}
  filters={[
    { count: listed?.length, label: m.library_filter_all(), value: 'all' },
    { count: missing?.length, label: m.library_availability_missing(), value: 'missing' },
  ]}
  loading={listed === undefined}
  onretry={load}
  shown={shown?.length ?? 0}
  title={m.library_movies()}
  bind:filter
>
  {#each shown ?? [] as movie (movie.id)}
    {@const state = movieAvailability(movie)}
    {@const presentation = availability(state)}
    <PosterCard
      badge={{ label: presentation.label, tone: presentation.badge }}
      href={titleHref(LibraryMediaKind.MOVIE, movie.tmdbId)}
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
