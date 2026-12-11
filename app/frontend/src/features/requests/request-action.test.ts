import { create } from '@bufbuild/protobuf'
import { expect, test } from 'vite-plus/test'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { TitleSeasonSchema, TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'

import { orderedSeasons, requestAction } from './request-action'

const seasons = (...states: TitleSeasonState[]) => states.map((state, index) => create(TitleSeasonSchema, { number: index + 1, state }))
const movie = (title: { inLibrary?: boolean; requested?: boolean }) => ({
  inLibrary: false,
  kind: LibraryMediaKind.MOVIE,
  requested: false,
  seasons: [],
  ...title,
})
const series = (...states: TitleSeasonState[]) => ({ inLibrary: false, kind: LibraryMediaKind.SERIES, requested: false, seasons: seasons(...states) })

const { NOT_WANTED, REQUESTED, SELECTED } = TitleSeasonState

test('a movie offers Request until it is requested, then Requested, and nothing once in the library', () => {
  expect(requestAction(movie({}))).toBe('request')
  expect(requestAction(movie({ requested: true }))).toBe('requested')
  expect(requestAction(movie({ inLibrary: true }))).toBeUndefined()
  expect(requestAction(movie({ inLibrary: true, requested: true }))).toBeUndefined()
})

test('a series offers Request while no season is selected or requested', () => {
  expect(requestAction(series(NOT_WANTED, NOT_WANTED))).toBe('request')
})

test('a series offers Request more once a season is selected or requested', () => {
  expect(requestAction(series(SELECTED, NOT_WANTED))).toBe('request-more')
  expect(requestAction(series(NOT_WANTED, REQUESTED))).toBe('request-more')
})

test('a series offers nothing once every season is selected or requested', () => {
  expect(requestAction(series(SELECTED, REQUESTED))).toBeUndefined()
})

test('a series without seasons offers nothing', () => {
  expect(requestAction(series())).toBeUndefined()
})

test('specials come after the numbered seasons', () => {
  const ordered = orderedSeasons([2, 0, 1].map((number) => create(TitleSeasonSchema, { number })))
  expect(ordered.map((season) => season.number)).toEqual([1, 2, 0])
})
