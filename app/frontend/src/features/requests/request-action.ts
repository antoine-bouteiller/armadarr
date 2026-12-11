import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'
import type { TitleSeason, TitleView } from '@/gen/armadarr/v1/requests_pb'

export type RequestAction = 'request' | 'request-more' | 'requested'

/** A season the library follows or a request waits for. Another request cannot ask for it. */
export const isWanted = (season: Pick<TitleSeason, 'state'>) =>
  season.state === TitleSeasonState.SELECTED || season.state === TitleSeasonState.REQUESTED

/** The only request button of a title page, or nothing when there is nothing left to request. */
export const requestAction = (title: Pick<TitleView, 'inLibrary' | 'kind' | 'requested' | 'seasons'>): RequestAction | undefined => {
  if (title.kind === LibraryMediaKind.MOVIE) {
    if (title.inLibrary) {
      return undefined
    }
    return title.requested ? 'requested' : 'request'
  }
  if (title.seasons.length === 0 || title.seasons.every(isWanted)) {
    return undefined
  }
  return title.seasons.some(isWanted) ? 'request-more' : 'request'
}

/** Specials sort after the numbered seasons. */
export const orderedSeasons = (seasons: readonly TitleSeason[]) =>
  seasons.toSorted((first, second) => (first.number || Infinity) - (second.number || Infinity))
