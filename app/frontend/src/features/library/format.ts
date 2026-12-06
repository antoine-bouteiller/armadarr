import { timestampDate } from '@bufbuild/protobuf/wkt'
import type { Timestamp } from '@bufbuild/protobuf/wkt'

import type { TitleRating } from '@/gen/armadarr/v1/library_pb'

// An air date is a calendar day stored at UTC midnight, so it is read in UTC to keep its day in every time zone.
const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' })

export const formatDate = (timestamp: Timestamp) => dateFormat.format(timestampDate(timestamp))

/** `S01E02`, with `S00` for specials. */
export const episodeCode = (season: number, episode: number) => `S${String(season).padStart(2, '0')}E${String(episode).padStart(2, '0')}`

export const seasonName = (season: number) => (season === 0 ? 'Specials' : `Season ${season}`)

export const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? '' : 's'}`

const voteFormat = new Intl.NumberFormat(undefined, { notation: 'compact' })

/** `TMDB 7.8 (12K votes)`, or nothing when TMDB has no votes for the title. */
export const tmdbRating = (rating: TitleRating | undefined) =>
  rating === undefined ? '' : `TMDB ${rating.score.toFixed(1)} (${voteFormat.format(rating.votes)} ${rating.votes === 1 ? 'vote' : 'votes'})`

const byteUnits = ['B', 'KB', 'MB', 'GB', 'TB']

export const formatBytes = (bytes: bigint) => {
  let value = Number(bytes)
  let unit = 0
  while (value >= 1000 && unit < byteUnits.length - 1) {
    value /= 1000
    unit += 1
  }
  return `${unit === 0 ? value : value.toFixed(value < 10 ? 1 : 0)} ${byteUnits[unit]}`
}
