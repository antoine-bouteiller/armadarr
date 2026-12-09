import type { Series } from '@/gen/armadarr/v1/library_pb'

export const episodeCode = (season: number, episode: number) => `S${String(season).padStart(2, '0')}E${String(episode).padStart(2, '0')}`

export const linkedEpisodes = (series: Series, episodeIds: readonly number[]) => {
  const linked = new Set(episodeIds)
  return series.seasons.flatMap((season) =>
    season.episodes.filter((episode) => linked.has(episode.id)).map((episode) => episodeCode(season.number, episode.number))
  )
}
