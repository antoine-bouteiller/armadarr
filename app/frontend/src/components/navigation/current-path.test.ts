import { expect, test } from 'vite-plus/test'

import { isCurrentPath } from './current-path'
import { navGroups } from './nav-items'

test('matches the home page only on itself', () => {
  expect(isCurrentPath('/', '/')).toBe(true)
  expect(isCurrentPath('/movies', '/')).toBe(false)
})

test('matches a section on itself and its descendants, not on a shared prefix', () => {
  expect(isCurrentPath('/settings', '/settings')).toBe(true)
  expect(isCurrentPath('/settings/indexers', '/settings')).toBe(true)
  expect(isCurrentPath('/series', '/settings')).toBe(false)
  expect(isCurrentPath('/settingsx', '/settings')).toBe(false)
})

test.each(['/movie/693134', '/tv/95396'])('the title page %s selects no navigation entry', (path) => {
  const current = navGroups.flatMap((group) => group.items).filter((item) => isCurrentPath(path, item.href))
  expect(current).toEqual([])
})
