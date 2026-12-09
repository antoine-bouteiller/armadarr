import { expect, test } from 'vite-plus/test'

import { reasonLabel } from './reason-label'

const codes = (episodeId: number) => (episodeId === 83 ? 'S02E03' : undefined)

test('shows an episode code when the episode is loaded and never a raw ID', () => {
  expect(reasonLabel('unaired (episode 83)', codes)).toBe('Not all covered episodes have aired. (S02E03)')
  expect(reasonLabel('unaired (episode 99)', codes)).toBe('Not all covered episodes have aired.')
  expect(reasonLabel('not_upgrade (file 3)', codes)).toBe('This release does not upgrade an existing file.')
  expect(reasonLabel('new_reason (file 3)', codes)).toBe('new reason')
})
