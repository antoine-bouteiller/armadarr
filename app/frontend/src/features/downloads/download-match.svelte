<script lang="ts">
  import type { DownloadLink } from '@/gen/armadarr/v1/download_activity_pb'
  import type { MovieSummary, Series } from '@/gen/armadarr/v1/library_pb'
  import { libraryClient } from '@/lib/client/api'

  import { linkedEpisodes } from './link'

  const { link }: { link: DownloadLink } = $props()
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
        const result = await libraryClient.getMovie({ id }, { signal })
        if (!signal.aborted) {
          movie = result.movie?.summary
        }
      } else {
        const { series: found } = await libraryClient.getSeries({ id }, { signal })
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

<span class="match" title={episodes.join(', ') || undefined}>
  {title ?? (movieId === undefined ? 'Linked series' : 'Linked movie')}{#if episodes.length > 0}
    · {episodes.slice(0, 4).join(', ')}{episodes.length > 4 ? ` +${episodes.length - 4}` : ''}
  {/if}
</span>

<style>
  .match {
    color: var(--text-muted);
    font: var(--t-footnote);
  }
</style>
