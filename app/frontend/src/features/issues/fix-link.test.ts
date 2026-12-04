import { expect, test } from 'vite-plus/test'

import { fixLink } from './fix-link'

test('a download client issue links to that client, whatever its reason', () => {
  for (const reason of ['client_unreachable', 'client_misconfigured']) {
    expect(fixLink({ reason, scope: 'c1', source: 'downloads.poller' })).toEqual({
      href: '/settings/download-clients?edit=c1',
      label: 'Edit client',
    })
  }
})

test('a scope is encoded so it cannot add to or end the query', () => {
  expect(fixLink({ reason: 'client_unreachable', scope: 'a b&edit=x#y', source: 'downloads.poller' })?.href).toBe(
    '/settings/download-clients?edit=a%20b%26edit%3Dx%23y'
  )
})

test('a guide sync issue opens the profiles screen whatever its scope', () => {
  expect(fixLink({ reason: 'guide_unavailable', scope: 'run', source: 'profiles.sync' })).toEqual({
    href: '/settings/profiles',
    label: 'Open profiles',
  })
})

test('a source or reason named like an object property has no fix link', () => {
  for (const source of ['constructor', 'toString', '__proto__', 'hasOwnProperty']) {
    expect(fixLink({ reason: 'constructor', scope: 'c1', source })).toBeUndefined()
  }
  expect(fixLink({ reason: 'constructor', scope: 'c1', source: 'profiles.sync' })?.label).toBe('Open profiles')
})

test('an issue of a source without an entry has no fix link', () => {
  expect(fixLink({ reason: 'unexpected_error', scope: 'run', source: 'library.scan' })).toBeUndefined()
  expect(fixLink({ reason: 'client_unreachable', scope: 'c1', source: 'downloads' })).toBeUndefined()
})
