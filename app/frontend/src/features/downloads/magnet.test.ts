import { expect, test } from 'vite-plus/test'

import { isMagnet, normalizeMagnet } from './magnet'

const hash = '0123456789abcdef0123456789abcdef01234567'

test.each([
  `magnet:?xt=urn:btih:${hash}`,
  `magnet:?dn=Dune&xt=urn:btih:${hash}&tr=udp%3A%2F%2Ftracker.example%3A80`,
  `magnet:?xt=urn%3Abtih%3A${hash}`,
  `MAGNET:?xt=urn:btmh:1220${hash}`,
  `  magnet:?xt=urn:btih:${hash}\n`,
])('accepts %j', (link) => {
  expect(isMagnet(link)).toBe(true)
})

test.each([
  '',
  'https://example.org/x.torrent',
  `magnet:?xxt=urn:btih:${hash}`,
  `magnet:?dn=xt=urn:btih:${hash}`,
  'magnet:?dn=Dune',
  `magnet:?xt=urn:sha1:${hash}`,
  `magnet:?xt=urn:btih:${hash}\nmagnet:?xt=urn:btih:${hash}`,
  `magnet:?xt=urn:btih:${hash} extra`,
])('rejects %j', (link) => {
  expect(isMagnet(link)).toBe(false)
})

test('encodes spaces in a pasted display name', () => {
  const link = normalizeMagnet(` magnet:?xt=urn:btih:${hash}&dn=Отчаянные домохозяйки / Сезон: 2 [2005] + Sub&tr=udp://t.example:80 `)

  expect(link).toBe(`magnet:?xt=urn:btih:${hash}&dn=Отчаянные%20домохозяйки%20/%20Сезон:%202%20[2005]%20+%20Sub&tr=udp://t.example:80`)
  expect(isMagnet(link)).toBe(true)
})

test.each([`magnet:?xt=urn:btih:${hash}\nmagnet:?xt=urn:btih:${hash}`, `magnet:?xt=urn:btih:${hash} extra`])(
  'still rejects %j after normalizing',
  (link) => {
    expect(isMagnet(normalizeMagnet(link))).toBe(false)
  }
)
