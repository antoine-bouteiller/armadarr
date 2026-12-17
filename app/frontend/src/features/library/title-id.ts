import type { page } from '$app/state'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'

const int32Max = 2 ** 31 - 1

/** The id a `/movie/<tmdb>`, `/tv/<tmdb>`, `/movies/<id>` or `/series/<id>` path names, or nothing for a segment that is not a positive 32-bit integer. */
export const parseTitleId = (segment: string) => {
  const id = /^[1-9]\d*$/.test(segment) ? Number(segment) : undefined
  return id !== undefined && id <= int32Max ? id : undefined
}

/** The title page of a movie or series, keyed by its TMDB id. */
export const titleHref = (kind: LibraryMediaKind, tmdbId: number): `/${string}` =>
  kind === LibraryMediaKind.MOVIE ? `/movie/${tmdbId}` : `/tv/${tmdbId}`

export const mediaTarget = (url: typeof page.url) => parseTitleId(url.searchParams.get('media') ?? '')

export const mediaHref = (kind: LibraryMediaKind, tmdbId: number, mediaFileId: number) => `${titleHref(kind, tmdbId)}?media=${mediaFileId}` as const
