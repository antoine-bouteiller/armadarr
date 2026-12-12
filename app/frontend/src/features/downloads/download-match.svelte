<script lang="ts">
  import type { Client } from '@connectrpc/connect'

  import TruncatedText from '@/components/ui/data-display/truncated-text/truncated-text.svelte'
  import type { DownloadLink } from '@/gen/armadarr/v1/download_activity_pb'
  import type { LibraryService, MovieSummary, Series } from '@/gen/armadarr/v1/library_pb'
  import { m } from '@/lib/paraglide/messages'

  import { linkedEpisodes } from './link'

  const { library, link }: { library: Client<typeof LibraryService>; link: DownloadLink } = $props()
  const movieId = $derived(link.coverage?.media.case === 'movieId' ? link.coverage.media.value : undefined)
  const seriesId = $derived(link.coverage?.media.case === 'series' ? link.coverage.media.value.seriesId : undefined)
  const episodeIds = $derived(link.coverage?.media.case === 'series' ? link.coverage.media.value.episodeIds : [])
  // Queue updates can repeat the same coverage. Re-read only when the episode set changes.
  const coverageKey = $derived(episodeIds.toSorted((left, right) => left - right).join(','))
  let movie = $state.raw<MovieSummary>()
  let series = $state.raw<Series>()
  let loadedCoverage = $state<string>()
  const currentMovie = $derived(movie?.id === movieId ? movie : undefined)
  const currentSeries = $derived(series?.summary?.id === seriesId ? series : undefined)
  const episodes = $derived(currentSeries === undefined || loadedCoverage !== coverageKey ? [] : linkedEpisodes(currentSeries, episodeIds))
  const title = $derived(currentMovie?.title ?? currentSeries?.summary?.title)

  const load = async (id: number, isMovie: boolean, coverage: string, signal: AbortSignal) => {
    try {
      if (isMovie) {
        const result = await library.getMovie({ id }, { signal })
        if (!signal.aborted) {
          movie = result.movie?.summary
        }
      } else {
        const { series: found } = await library.getSeries({ id }, { signal })
        if (!signal.aborted) {
          series = found
          loadedCoverage = coverage
        }
      }
    } catch {
      // A catalog read failure does not change the queue's recorded attribution.
    }
  }

  $effect(() => {
    const id = movieId ?? seriesId
    if (id === undefined) {
      return
    }
    const controller = new AbortController()
    loadedCoverage = undefined
    void load(id, movieId === id, movieId === undefined ? coverageKey : '', controller.signal)
    return () => controller.abort()
  })
</script>

<a class="title" href="/{movieId === undefined ? 'series' : 'movies'}/{movieId ?? seriesId}">
  <TruncatedText text={title ?? (movieId === undefined ? m.downloads_linked_series() : m.downloads_linked_movie())} />
</a>
{#if episodes.length > 0}
  <span class="episodes" title={episodes.join(', ')}>{episodes.slice(0, 3).join(', ')}{episodes.length > 3 ? ` +${episodes.length - 3}` : ''}</span>
{/if}

<style>
  .title,
  .episodes {
    display: block;
  }

  .episodes {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .title {
    color: var(--text);
  }

  .title:hover {
    text-decoration: underline;
  }

  .episodes {
    color: var(--text-muted);
    font: var(--t-footnote);
  }

  @container table-wrap (max-width: 900px) {
    .title,
    .episodes {
      display: inline;
    }

    .episodes::before {
      content: ' · ';
    }
  }
</style>
