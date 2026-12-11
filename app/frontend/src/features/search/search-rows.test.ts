import { create } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import { SearchKind, SearchRowSchema } from '@/gen/armadarr/v1/requests_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { arrowTarget, groupRows, initials, rowCaption, rowHref, rowKey } from './search-rows'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const row = (kind: SearchKind, tmdbId: number, inLibrary = false, year = 0) =>
  create(SearchRowSchema, { inLibrary, kind, name: `n${tmdbId}`, tmdbId, year })

test('a row is keyed by its kind and TMDB id, so a movie and a person of the same number differ', () => {
  expect(rowKey(row(SearchKind.MOVIE, 7))).toBe('movie:7')
  expect(rowKey(row(SearchKind.SERIES, 7))).toBe('series:7')
  expect(rowKey(row(SearchKind.PERSON, 7))).toBe('person:7')
})

test('a movie and a series open their title page, and a person opens none', () => {
  expect(rowHref(row(SearchKind.MOVIE, 7))).toBe('/movie/7')
  expect(rowHref(row(SearchKind.SERIES, 81))).toBe('/tv/81')
  expect(rowHref(row(SearchKind.PERSON, 7))).toBeUndefined()
})

test('rows the library holds come first, and each group keeps the order the rows came in', () => {
  const rows = [
    row(SearchKind.SERIES, 7),
    row(SearchKind.PERSON, 7),
    row(SearchKind.MOVIE, 18),
    row(SearchKind.SERIES, 81, true),
    row(SearchKind.MOVIE, 7, true),
  ]
  expect(groupRows(rows).map(({ heading, rows: group }) => [heading, group.map(rowKey)])).toEqual([
    ['In your library', ['series:81', 'movie:7']],
    ['More results', ['series:7', 'person:7', 'movie:18']],
  ])
})

test('a group without rows is left out', () => {
  expect(groupRows([row(SearchKind.MOVIE, 1)]).map(({ key }) => key)).toEqual(['more'])
  expect(groupRows([row(SearchKind.MOVIE, 1, true)]).map(({ key }) => key)).toEqual(['library'])
  expect(groupRows([])).toEqual([])
})

test('a caption names the kind and the year, and a person offers their titles', () => {
  expect(rowCaption(row(SearchKind.MOVIE, 1, false, 1984))).toBe('Movie · 1984')
  expect(rowCaption(row(SearchKind.SERIES, 1, false, 2024))).toBe('Series · 2024')
  expect(rowCaption(row(SearchKind.MOVIE, 1))).toBe('Movie')
  expect(rowCaption(row(SearchKind.SERIES, 1))).toBe('Series')
  expect(rowCaption(row(SearchKind.PERSON, 1))).toBe('Person · View titles')

  void setLocale('fr', { reload: false })

  expect(rowCaption(row(SearchKind.MOVIE, 1, false, 1984))).toBe('Film · 1984')
  expect(rowCaption(row(SearchKind.PERSON, 1))).toBe('Personne · Voir les titres')
})

test('a portrait is replaced by up to two initials', () => {
  expect(initials('Rebecca Ferguson')).toBe('RF')
  expect(initials('Denis')).toBe('D')
  expect(initials('Mary Jane Watson')).toBe('MJ')
  expect(initials('  ')).toBe('')
  expect(initials('Émilie Dequenne')).toBe('ÉD')
})

test('the arrow keys step through the rows and back to the field', () => {
  expect(arrowTarget('ArrowDown', -1, 3)).toBe(0)
  expect(arrowTarget('ArrowDown', 1, 3)).toBe(2)
  expect(arrowTarget('ArrowDown', 2, 3)).toBe(2)
  expect(arrowTarget('ArrowUp', 1, 3)).toBe(0)
  expect(arrowTarget('ArrowUp', 0, 3)).toBe(-1)
  expect(arrowTarget('ArrowUp', -1, 3)).toBe(-1)
  expect(arrowTarget('ArrowDown', -1, 0)).toBe(-1)
  expect(arrowTarget('x', 1, 3)).toBe(1)
})
