import { create } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { TitleReleaseType, TitleViewSchema } from '@/gen/armadarr/v1/requests_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { detailRows } from './details'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const dune = create(TitleViewSchema, {
  details: {
    budget: 190_000_000n,
    companies: ['Legendary Pictures'],
    imdbId: 'tt15239678',
    productionCountries: ['US', 'CA'],
    releaseDates: [
      { date: '2024-02-28', type: TitleReleaseType.THEATRICAL },
      { date: '2024-04-16', type: TitleReleaseType.DIGITAL },
    ],
    status: 'Released',
    trailerKey: 'Way9Dexny3w',
  },
  kind: LibraryMediaKind.MOVIE,
  originalLanguage: 'en',
  tmdbId: 693_134,
})

const rowOf = (rows: ReturnType<typeof detailRows>, label: string) => rows.find((row) => row.label === label)

test('a movie lists its status, release dates, money, language, countries, studios and links', () => {
  const rows = detailRows(dune)
  expect(rows.map((row) => [row.label, row.value])).toEqual([
    ['Status', 'Released'],
    ['Theatrical release', 'Feb 28, 2024'],
    ['Digital release', 'Apr 16, 2024'],
    ['Budget', '$190,000,000'],
    ['Original language', 'English'],
    ['Production countries', 'United States, Canada'],
    ['Studios', 'Legendary Pictures'],
    ['Links', undefined],
  ])
  expect(rowOf(rows, 'Links')?.links).toEqual([
    { href: 'https://www.themoviedb.org/movie/693134', label: 'TMDB' },
    { href: 'https://www.imdb.com/title/tt15239678/', label: 'IMDb' },
    { href: 'https://www.youtube.com/watch?v=Way9Dexny3w', label: 'Trailer' },
  ])
})

test('a series lists its air dates, networks and TVDB link instead of release dates', () => {
  const series = create(TitleViewSchema, {
    details: {
      companies: ['Apple TV+'],
      firstAirDate: '2022-02-18',
      nextAirDate: '2027-01-15',
      productionCountries: ['US'],
      status: 'Returning Series',
      tvdbId: 371_980,
    },
    kind: LibraryMediaKind.SERIES,
    tmdbId: 95_396,
  })
  const rows = detailRows(series)
  expect(rows.map((row) => row.label)).toEqual(['Status', 'First aired', 'Next episode', 'Production country', 'Networks', 'Links'])
  expect(rowOf(rows, 'Links')?.links?.map((link) => link.label)).toEqual(['TMDB', 'TVDB'])
})

test('a title without details keeps only its TMDB link', () => {
  const rows = detailRows(create(TitleViewSchema, { kind: LibraryMediaKind.MOVIE, tmdbId: 7 }))
  expect(rows).toEqual([{ label: 'Links', links: [{ href: 'https://www.themoviedb.org/movie/7', label: 'TMDB' }] }])
})

test('a library title shows its folder before the links', () => {
  const rows = detailRows(dune, '/mnt/media/movies/Dune Part Two (2024)')
  expect(rows.slice(-2).map((row) => [row.label, row.value])).toEqual([
    ['Folder', '/mnt/media/movies/Dune Part Two (2024)'],
    ['Links', undefined],
  ])
})

test('dates, money, language and countries follow the current locale', () => {
  void setLocale('fr', { reload: false })
  const rows = detailRows(dune)
  expect(rowOf(rows, 'Sortie en salles')?.value).toBe('28 févr. 2024')
  expect(rowOf(rows, 'Langue d’origine')?.value).toBe('anglais')
  expect(rowOf(rows, 'Pays de production')?.value).toBe('États-Unis, Canada')
  expect(rowOf(rows, 'Budget')?.value).toMatch(/190\u202f000\u202f000\s\$US/u)
})
