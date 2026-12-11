import { expect, test } from 'vite-plus/test'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'

import { parseTitleId, titleHref } from './title-id'

test('a positive integer names a title', () => {
  expect(parseTitleId('42')).toBe(42)
})

test.each(['', '0', '-1', '007', '1.5', '1e3', 'abc', '2147483648'])('%j names no title', (segment) => {
  expect(parseTitleId(segment)).toBeUndefined()
})

test('a movie and a series open their own title page by TMDB id', () => {
  expect(titleHref(LibraryMediaKind.MOVIE, 693_134)).toBe('/movie/693134')
  expect(titleHref(LibraryMediaKind.SERIES, 95_396)).toBe('/tv/95396')
})
