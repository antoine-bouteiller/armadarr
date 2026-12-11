import { titleHref } from '@/features/library/title-id'
import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { SearchKind } from '@/gen/armadarr/v1/requests_pb'
import type { SearchRow } from '@/gen/armadarr/v1/requests_pb'
import { m } from '@/lib/paraglide/messages'

const kinds = new Map([
  [SearchKind.MOVIE, 'movie'],
  [SearchKind.SERIES, 'series'],
  [SearchKind.PERSON, 'person'],
])

/** A row's identity among the rows of one answer, such as `movie:7`. */
export const rowKey = (row: Pick<SearchRow, 'kind' | 'tmdbId'>) => `${kinds.get(row.kind) ?? 'unknown'}:${row.tmdbId}`

/** The title page a movie or series row opens. A person has none. */
export const rowHref = (row: Pick<SearchRow, 'kind' | 'tmdbId'>) => {
  if (row.kind === SearchKind.MOVIE) {
    return titleHref(LibraryMediaKind.MOVIE, row.tmdbId)
  }
  return row.kind === SearchKind.SERIES ? titleHref(LibraryMediaKind.SERIES, row.tmdbId) : undefined
}

/** The rows the library holds, then the others, each in the order they came. */
export const groupRows = (rows: readonly SearchRow[]) => {
  const groups = [
    { heading: m.search_group_library(), key: 'library', rows: rows.filter((row) => row.inLibrary) },
    { heading: m.search_group_more(), key: 'more', rows: rows.filter((row) => !row.inLibrary) },
  ]
  return groups.filter((group) => group.rows.length > 0)
}

export const rowCaption = (row: Pick<SearchRow, 'kind' | 'year'>) => {
  const dated = row.year > 0
  if (row.kind === SearchKind.PERSON) {
    return m.search_caption_person()
  }
  if (row.kind === SearchKind.MOVIE) {
    return dated ? m.search_caption_movie({ year: row.year }) : m.search_caption_movie_undated()
  }
  return dated ? m.search_caption_series({ year: row.year }) : m.search_caption_series_undated()
}

/** The letters of a person's name that stand in for a portrait. */
export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter((word) => word !== '')
    .map((word) => word.codePointAt(0))
    .filter((point) => point !== undefined)
    .slice(0, 2)
    .map((point) => String.fromCodePoint(point))
    .join('')

/** The row to focus after an arrow key, where `-1` is the field and `current` is the focused row or `-1`. */
export const arrowTarget = (key: string, current: number, count: number) => {
  if (count === 0) {
    return -1
  }
  if (key === 'ArrowDown') {
    return Math.min(current + 1, count - 1)
  }
  return key === 'ArrowUp' ? Math.max(current - 1, -1) : current
}
