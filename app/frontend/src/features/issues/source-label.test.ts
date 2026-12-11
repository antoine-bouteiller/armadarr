import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { fixLink } from './fix-link'
import { sourceLabel } from './source-label'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('a known source is labelled in the current locale and an unknown one keeps its name', () => {
  expect(sourceLabel('library.scan')).toBe('Library scan')
  expect(sourceLabel('custom.job')).toBe('custom.job')
  void setLocale('fr', { reload: false })
  expect(sourceLabel('library.scan')).toBe('Analyse de la bibliothèque')
  expect(sourceLabel('custom.job')).toBe('custom.job')
})

test('a fix link is labelled in the current locale', () => {
  const issue = { reason: 'unreachable', scope: '7', source: 'downloads.poller' }
  expect(fixLink(issue)?.label).toBe('Edit client')
  void setLocale('fr', { reload: false })
  expect(fixLink(issue)?.label).toBe('Modifier le client')
})
