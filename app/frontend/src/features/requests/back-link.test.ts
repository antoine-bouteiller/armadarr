import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { resolveBack } from './back-link'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const openedFrom = (path: string) => ({ entryId: 'opener', url: new URL(path, 'http://localhost').href })
const movie = { kind: LibraryMediaKind.MOVIE, libraryBlock: true }

test('a grid opener names that grid', () => {
  expect(resolveBack({ ...movie, opener: openedFrom('/movies') })).toEqual({ entryId: 'opener', href: '/movies', label: 'Movies', search: false })
  expect(resolveBack({ ...movie, opener: openedFrom('/series') })).toEqual({ entryId: 'opener', href: '/series', label: 'Series', search: false })
})

test('a Discover opener is labelled Discover', () => {
  expect(resolveBack({ ...movie, opener: openedFrom('/discover') })).toEqual({
    entryId: 'opener',
    href: '/discover',
    label: 'Discover',
    search: false,
  })
})

test('search results lead back to the results, and a person from search to their credits', () => {
  expect(resolveBack({ ...movie, opener: openedFrom('/discover/search?q=dune') })).toEqual({
    entryId: 'opener',
    href: '/discover/search?q=dune',
    label: 'Back to results',
    search: true,
  })
  expect(resolveBack({ ...movie, opener: openedFrom('/discover/search?q=dune&person=7') })).toMatchObject({
    entryId: 'opener',
    label: 'Back to credits',
    search: true,
  })
})

test('opened directly, a title with the library block leads to the grid of its kind', () => {
  expect(resolveBack({ kind: LibraryMediaKind.MOVIE, libraryBlock: true })).toEqual({
    href: '/movies',
    label: 'Movies',
    search: false,
  })
  expect(resolveBack({ kind: LibraryMediaKind.SERIES, libraryBlock: true })).toEqual({
    href: '/series',
    label: 'Series',
    search: false,
  })
})

test('opened directly, a title without the library block leads to Discover', () => {
  expect(resolveBack({ kind: LibraryMediaKind.MOVIE, libraryBlock: false })).toEqual({
    href: '/discover',
    label: 'Discover',
    search: false,
  })
})

test('an opener that is not a screen of its own, such as another title, leaves the default', () => {
  expect(resolveBack({ ...movie, opener: openedFrom('/tv/95396') })).toMatchObject({ href: '/movies' })
  expect(resolveBack({ ...movie, opener: openedFrom('/movies/12') })).toMatchObject({ href: '/movies' })
})

test('labels follow the locale', () => {
  void setLocale('fr', { reload: false })
  expect(resolveBack({ ...movie, opener: openedFrom('/discover/search?q=dune&person=7') }).label).toBe('Retour aux crédits')
  expect(resolveBack({ kind: LibraryMediaKind.MOVIE, libraryBlock: true }).label).toBe('Films')
})
