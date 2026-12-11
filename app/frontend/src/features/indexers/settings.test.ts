import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { nyaaFilters, urlError } from './settings'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test.each([
  [false, 'http:///example.invalid/feed'],
  [false, String.raw`https://example.invalid\feed`],
  [false, 'https://exam\tple.invalid/feed'],
  [true, 'https://example.invalid/feed#section'],
  [false, 'https://@example.invalid/feed'],
  [false, 'https://example.invalid/feed?%41pIkEy=example'],
  [true, 'https://example.invalid/feed?PaSsKeY'],
  [true, 'https://example.invalid/feed?filter=%2G'],
  [false, 'https://example.invalid/feed?filter=a;b'],
  [false, 'https://example.invalid/%broken'],
] as const)('rejects an invalid indexer URL (feed: %s): %s', (feed, url) => {
  expect(urlError(url, feed)).toBeDefined()
})

test('accepts a credential-free URL with escaped query values', () => {
  expect(urlError('http://localhost:9117/feed?filter=%ff%3B%23&limit=50', true)).toBeUndefined()
})

test('localizes the URL errors and the Nyaa filters', () => {
  expect(urlError('example', true)).toBe('Enter an absolute HTTP or HTTPS URL.')
  expect(nyaaFilters().map(({ label }) => label)).toEqual(['None', 'No remakes', 'Trusted only'])
  void setLocale('fr', { reload: false })
  expect(urlError('example', true)).toBe('Saisissez une URL HTTP ou HTTPS absolue.')
  expect(nyaaFilters().map(({ label }) => label)).toEqual(['Aucun', 'Sans remakes', 'De confiance uniquement'])
})
