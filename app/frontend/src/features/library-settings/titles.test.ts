import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { titles } from './titles'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('counts titles of a kind in English', () => {
  expect(titles(LibraryMediaKind.MOVIE, 1)).toBe('1 movie')
  expect(titles(LibraryMediaKind.MOVIE, 3)).toBe('3 movies')
  expect(titles(LibraryMediaKind.SERIES, 2)).toBe('2 series')
})

test('counts titles of a kind in French', () => {
  void setLocale('fr', { reload: false })
  expect(titles(LibraryMediaKind.MOVIE, 0)).toBe('0 film')
  expect(titles(LibraryMediaKind.MOVIE, 3)).toBe('3 films')
  expect(titles(LibraryMediaKind.SERIES, 1)).toBe('1 série')
  expect(titles(LibraryMediaKind.SERIES, 2)).toBe('2 séries')
})
