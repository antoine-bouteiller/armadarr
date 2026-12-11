import { expect, test } from 'vite-plus/test'

import { Surface } from '@/gen/armadarr/v1/session_pb'

import { isCurrentPath } from './current-path'
import { isVisibleOn, searchPath, startLink, tabBarItems, visibleNavGroups } from './surface-routes'

const labels = (items: readonly { label: string }[]) => items.map((item) => item.label)

test('the public surface shows only Discover and Requests, and starts at Requests', () => {
  expect(isVisibleOn(Surface.PUBLIC, '/discover')).toBe(true)
  expect(isVisibleOn(Surface.PUBLIC, '/requests')).toBe(true)
  for (const path of ['/', '/settings', '/settings/tasks', '/issues', '/requests/42']) {
    expect(isVisibleOn(Surface.PUBLIC, path)).toBe(false)
  }
  expect(visibleNavGroups(Surface.PUBLIC).flatMap((group) => labels(group.items))).toEqual(['Discover', 'Requests'])
  expect(startLink(Surface.PUBLIC).href).toBe('/requests')
})

test('the search page is visible on both surfaces, and is no navigation entry of its own', () => {
  for (const surface of [Surface.PUBLIC, Surface.PRIVATE]) {
    expect(isVisibleOn(surface, searchPath)).toBe(true)
  }
  expect(searchPath).toBe('/discover/search')
  expect(isVisibleOn(Surface.PUBLIC, '/discover/search/extra')).toBe(false)
  expect(visibleNavGroups(Surface.PUBLIC).flatMap((group) => group.items.map((item) => item.href))).not.toContain(searchPath)
})

test('a title page is visible on both surfaces', () => {
  for (const surface of [Surface.PUBLIC, Surface.PRIVATE]) {
    expect(isVisibleOn(surface, '/movie/693134')).toBe(true)
    expect(isVisibleOn(surface, '/tv/95396')).toBe(true)
  }
  for (const path of ['/movie', '/movie/abc', '/movie/0', '/tv/95396/extra', '/movies/1', '/series/1']) {
    expect(isVisibleOn(Surface.PUBLIC, path)).toBe(false)
  }
})

test('the private surface shows every route, and starts at Today', () => {
  for (const path of ['/', '/settings', '/settings/tasks', '/issues', '/requests/42']) {
    expect(isVisibleOn(Surface.PRIVATE, path)).toBe(true)
  }
  expect(visibleNavGroups(Surface.PRIVATE).flatMap((group) => labels(group.items))).toEqual(
    expect.arrayContaining(['Today', 'Requests', 'Downloads', 'Indexers', 'Issues', 'Settings'])
  )
  expect(startLink(Surface.PRIVATE).href).toBe('/')
})

test('the tab bar keeps four sections and moves the rest to More', () => {
  const { more, tabs } = tabBarItems(Surface.PRIVATE)
  expect(labels(tabs)).toEqual(['Today', 'Movies', 'Series', 'Downloads'])
  expect(labels(more)).toEqual(['Discover', 'Requests', 'Subtitles', 'Indexers', 'Activity', 'Issues', 'Settings'])
  expect(more.some((item) => isCurrentPath('/settings/download-clients', item.href))).toBe(true)
})

test('Issues sits in the Manage group right before Settings', () => {
  const manage = visibleNavGroups(Surface.PRIVATE).find((group) => group.label === 'Manage')
  const manageLabels = labels(manage?.items ?? [])
  expect(manageLabels.at(-1)).toBe('Settings')
  expect(manageLabels.at(-2)).toBe('Issues')
  expect(manage?.items.find((item) => item.label === 'Issues')?.href).toBe('/issues')
})

test('on the public surface the tab bar holds Discover and Requests and More holds no section', () => {
  const { more, tabs } = tabBarItems(Surface.PUBLIC)
  expect(labels(tabs)).toEqual(['Discover', 'Requests'])
  expect(more).toEqual([])
})
