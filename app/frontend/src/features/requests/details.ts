import { create } from '@bufbuild/protobuf'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { TitleDetailsSchema, TitleReleaseType } from '@/gen/armadarr/v1/requests_pb'
import type { TitleDetails, TitleView } from '@/gen/armadarr/v1/requests_pb'
import { languageName, numberFormat, regionName } from '@/lib/i18n/format'
import { m } from '@/lib/paraglide/messages'

import { isoDate, statusLabel } from './title-display'

export interface DetailRow {
  label: string
  links?: readonly { href: string; label: string }[]
  mono?: boolean
  value?: string
}

const releaseLabels = {
  [TitleReleaseType.UNSPECIFIED]: () => '',
  [TitleReleaseType.THEATRICAL]: () => m.title_release_theatrical(),
  [TitleReleaseType.DIGITAL]: () => m.title_release_digital(),
  [TitleReleaseType.PHYSICAL]: () => m.title_release_physical(),
} satisfies Record<TitleReleaseType, () => string>

const dollars = (amount: bigint) =>
  amount > 0n ? numberFormat({ currency: 'USD', maximumFractionDigits: 0, style: 'currency' }).format(Number(amount)) : ''

const trailerUrl = (key: string) => `https://www.youtube.com/watch?v=${key}`

const links = (title: TitleView, details: TitleDetails) => {
  const page = `https://www.themoviedb.org/${title.kind === LibraryMediaKind.MOVIE ? 'movie' : 'tv'}/${title.tmdbId}`
  return [
    { href: page, label: 'TMDB' },
    ...(details.imdbId === '' ? [] : [{ href: `https://www.imdb.com/title/${details.imdbId}/`, label: 'IMDb' }]),
    ...(details.tvdbId > 0 ? [{ href: `https://thetvdb.com/dereferrer/series/${details.tvdbId}`, label: 'TVDB' }] : []),
    ...(details.trailerKey === '' ? [] : [{ href: trailerUrl(details.trailerKey), label: m.title_trailer() }]),
  ]
}

/** The rows of the details panel. A row TMDB has no value for is left out. `folder` is set for a library title. */
export const detailRows = (title: TitleView, folder?: string): DetailRow[] => {
  const details = title.details ?? create(TitleDetailsSchema)
  const countries = details.productionCountries.map(regionName)
  const rows: DetailRow[] = [
    { label: m.title_detail_status(), value: statusLabel(details.status) },
    ...details.releaseDates.map((release) => ({ label: releaseLabels[release.type](), value: isoDate(release.date) })),
    { label: m.title_detail_first_aired(), value: isoDate(details.firstAirDate) },
    { label: m.title_detail_next_episode(), value: isoDate(details.nextAirDate) },
    { label: m.title_detail_last_aired(), value: isoDate(details.lastAirDate) },
    { label: m.title_detail_budget(), value: dollars(details.budget) },
    { label: m.title_detail_revenue(), value: dollars(details.revenue) },
    { label: m.title_detail_original_language(), value: title.originalLanguage === '' ? '' : languageName(title.originalLanguage) },
    { label: m.title_detail_production_countries({ count: countries.length }), value: countries.join(', ') },
    { label: title.kind === LibraryMediaKind.MOVIE ? m.title_detail_studios() : m.title_detail_networks(), value: details.companies.join(', ') },
  ]
  return [
    ...rows.filter((row) => row.label !== '' && row.value !== ''),
    ...(folder === undefined ? [] : [{ label: m.library_folder(), mono: true, value: folder }]),
    { label: m.title_detail_links(), links: links(title, details) },
  ]
}
