import { expect, test } from 'vite-plus/test'

import { fixLink } from './fix-link'

test('a download client issue links to that client, whatever its reason', () => {
  for (const reason of ['client_unreachable', 'client_misconfigured']) {
    expect(fixLink({ reason, scope: '7', source: 'downloads.poller' })).toEqual({
      href: '/settings/download-clients?edit=7',
      label: 'Edit client',
    })
  }
})

test('a scope is encoded so it cannot add to or end the query', () => {
  expect(fixLink({ reason: 'client_unreachable', scope: 'a b&edit=x#y', source: 'downloads.poller' })?.href).toBe(
    '/settings/download-clients?edit=a%20b%26edit%3Dx%23y'
  )
})

test('an indexer issue focuses its indexer regardless of the failure reason', () => {
  for (const reason of ['indexer_failing', 'indexer_misconfigured']) {
    expect(fixLink({ reason, scope: '12', source: 'indexers.calls' })).toEqual({
      href: '/settings/indexers?focus=12',
      label: 'Open indexer',
    })
  }
})

test('a subtitle provider issue focuses the account from its scope', () => {
  const issue = { reason: 'subtitle_provider_failing', scope: 'provider/7', source: 'subtitles.providers' }
  expect(fixLink(issue)).toEqual({ href: '/settings/subtitles?focus=7', label: 'Open provider' })
  expect(fixLink({ ...issue, scope: 'provider/7?focus=2' })).toBeUndefined()
})

test('a translation provider issue focuses its provider by name, apart from the subtitle provider IDs', () => {
  const issue = { reason: 'subtitle_provider_failing', scope: 'provider/gemini', source: 'subtitles.translation' }
  expect(fixLink(issue)).toEqual({ href: '/settings/subtitles?focus=gemini', label: 'Open provider' })
  expect(fixLink({ ...issue, scope: 'provider/1' })).toBeUndefined()
})

test('a guide sync issue opens the profiles screen whatever its scope', () => {
  expect(fixLink({ reason: 'guide_unavailable', scope: 'run', source: 'profiles.sync' })).toEqual({
    href: '/settings/profiles',
    label: 'Open profiles',
  })
})

test('subtitle issues open the exact video on the TMDB title, never the library ID', () => {
  const params = { media_file_id: '82', tmdb_id: '600' }
  const missing = { params, reason: 'missing_subtitle', scope: 'series/7', source: 'subtitles.search' }
  expect(fixLink(missing)).toEqual({ href: '/tv/600?media=82', label: 'Open file' })
  expect(fixLink({ params, reason: 'unverified_subtitle', scope: 'movie/7', source: 'subtitles.check' })?.href).toBe('/movie/600?media=82')
  expect(fixLink({ ...missing, params: { ...params, media_file_id: '82&media=1' } })).toBeUndefined()
  expect(fixLink({ ...missing, scope: 'run' })).toBeUndefined()
})

test('a source or reason named like an object property has no fix link', () => {
  for (const source of ['constructor', 'toString', '__proto__', 'hasOwnProperty']) {
    expect(fixLink({ reason: 'constructor', scope: '7', source })).toBeUndefined()
  }
  expect(fixLink({ reason: 'constructor', scope: '7', source: 'profiles.sync' })?.label).toBe('Open profiles')
})

test('an issue of a source without an entry has no fix link', () => {
  expect(fixLink({ reason: 'unexpected_error', scope: 'run', source: 'library.scan' })).toBeUndefined()
  expect(fixLink({ reason: 'client_unreachable', scope: '7', source: 'downloads' })).toBeUndefined()
})

test('every import issue opens its exact client and opaque item scope on Downloads', () => {
  for (const reason of [
    'unmatched_file',
    'ambiguous',
    'transcode_failed',
    'import_failed',
    'import_file_failed',
    'multi_episode_file',
    'not_an_upgrade',
  ]) {
    expect(fixLink({ reason, scope: '7/Box:A/Part?x&y+#z', source: 'downloads.import' })).toEqual({
      href: '/downloads?focus=7%2FBox%3AA%2FPart%3Fx%26y%2B%23z',
      label: 'Open download',
    })
  }
})
