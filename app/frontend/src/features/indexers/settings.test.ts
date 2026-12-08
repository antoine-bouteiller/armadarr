import { expect, test } from 'vite-plus/test'

import { urlError } from './settings'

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
