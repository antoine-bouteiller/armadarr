import { expect, test } from 'vite-plus/test'

import { Surface } from '@/gen/armadarr/v1/session_pb'

import { isCurrentPath } from './current-path'
import { isVisibleOn, startLink, tabBarItems, visibleNavGroups } from './surface-routes'

const labels = (items: readonly { label: string }[]) => items.map((item) => item.label)

test('the public surface shows only Discover and Requests, and starts at Requests', () => {
  expect(isVisibleOn(Surface.PUBLIC, '/discover')).toBe(true)
  expect(isVisibleOn(Surface.PUBLIC, '/requests')).toBe(true)
  for (const path of ['/', '/settings', '/requests/42']) {
    expect(isVisibleOn(Surface.PUBLIC, path)).toBe(false)
  }
  expect(visibleNavGroups(Surface.PUBLIC).flatMap((group) => labels(group.items))).toEqual(['Discover', 'Requests'])
  expect(startLink(Surface.PUBLIC).href).toBe('/requests')
})

test('the private surface shows every route, and starts at Today', () => {
  for (const path of ['/', '/settings', '/requests/42']) {
    expect(isVisibleOn(Surface.PRIVATE, path)).toBe(true)
  }
  expect(visibleNavGroups(Surface.PRIVATE).flatMap((group) => labels(group.items))).toEqual(
    expect.arrayContaining(['Today', 'Requests', 'Downloads', 'Indexers', 'Settings'])
  )
  expect(startLink(Surface.PRIVATE).href).toBe('/')
})

test('the tab bar keeps four sections and moves the rest to More', () => {
  const { more, tabs } = tabBarItems(Surface.PRIVATE)
  expect(labels(tabs)).toEqual(['Today', 'Movies', 'Series', 'Downloads'])
  expect(labels(more)).toEqual(['Discover', 'Requests', 'Subtitles', 'Indexers', 'Activity', 'Settings'])
  expect(more.some((item) => isCurrentPath('/settings/download-clients', item.href))).toBe(true)
})

test('on the public surface the tab bar holds Discover and Requests and More holds no section', () => {
  const { more, tabs } = tabBarItems(Surface.PUBLIC)
  expect(labels(tabs)).toEqual(['Discover', 'Requests'])
  expect(more).toEqual([])
})
