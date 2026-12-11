import { afterEach, expect, test } from 'vite-plus/test'

import { m } from '@/lib/paraglide/messages'
import { setLocale } from '@/lib/paraglide/runtime'

import { formatBytes, seasonName, tmdbVotes } from './format'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('names a season and groups votes in English', () => {
  expect(seasonName(0)).toBe('Specials')
  expect(seasonName(2)).toBe('Season 2')
  expect(tmdbVotes(1234)).toBe('1,234 votes')
  expect(tmdbVotes(1)).toBe('1 vote')
  expect(formatBytes(3_400_000_000n)).toBe('3.4 GB')
  expect(formatBytes(1_150_000_000n)).toBe('1.1 GB')
})

test('names a season and groups votes in French', () => {
  void setLocale('fr', { reload: false })
  expect(seasonName(0)).toBe('Épisodes spéciaux')
  expect(seasonName(2)).toBe('Saison 2')
  expect(tmdbVotes(1234)).toBe('1\u202f234 votes')
  expect(tmdbVotes(1)).toBe('1 vote')
  expect(formatBytes(3_400_000_000n)).toBe('3,4 GB')
})

test('the release summary agrees with the shown and hidden counts separately', () => {
  expect(m.library_releases_summary({ count: 2, hidden: 1 }, { locale: 'fr' })).toBe('2 releases affichées · 1 masquée selon la qualité')
  expect(m.library_releases_summary({ count: 1, hidden: 3 }, { locale: 'fr' })).toBe('1 release affichée · 3 masquées selon la qualité')
  expect(m.library_releases_summary({ count: 1, hidden: 0 }, { locale: 'en' })).toBe('1 release shown · 0 hidden by quality')
})
