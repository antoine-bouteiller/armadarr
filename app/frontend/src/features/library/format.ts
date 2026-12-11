import { timestampDate } from '@bufbuild/protobuf/wkt'
import type { Timestamp } from '@bufbuild/protobuf/wkt'

import { dateTimeFormat, numberFormat } from '@/lib/i18n/format'

// An air date is a calendar day stored at UTC midnight, so it is read in UTC to keep its day in every time zone.
export const formatDate = (timestamp: Timestamp) => dateTimeFormat({ dateStyle: 'medium', timeZone: 'UTC' }).format(timestampDate(timestamp))

/** `S01E02`, with `S00` for specials. */
export const episodeCode = (season: number, episode: number) => `S${String(season).padStart(2, '0')}E${String(episode).padStart(2, '0')}`

export const seasonName = (season: number) => (season === 0 ? 'Specials' : `Season ${season}`)

export const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? '' : 's'}`

/** `12,345 votes`. */
export const tmdbVotes = (votes: number) => `${numberFormat().format(votes)} ${votes === 1 ? 'vote' : 'votes'}`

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
