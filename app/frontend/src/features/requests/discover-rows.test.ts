import { afterEach, expect, test } from 'vite-plus/test'

import { DiscoverList } from '@/gen/armadarr/v1/requests_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { discoverHeading } from './discover-rows'

afterEach(() => {
  void setLocale('en', { reload: false })
})

test('each list has a heading in the locale', () => {
  expect(
    [DiscoverList.TRENDING, DiscoverList.POPULAR_MOVIES, DiscoverList.POPULAR_SERIES, DiscoverList.UPCOMING_MOVIES].map(discoverHeading)
  ).toEqual(['Trending', 'Popular movies', 'Popular series', 'Upcoming movies'])

  void setLocale('fr', { reload: false })

  expect(discoverHeading(DiscoverList.TRENDING)).toBe('Tendances')
})

test('a list this client does not know has no heading', () => {
  expect(discoverHeading(DiscoverList.UNSPECIFIED)).toBeUndefined()
})
