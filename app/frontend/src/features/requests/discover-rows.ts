import { DiscoverList } from '@/gen/armadarr/v1/requests_pb'
import { m } from '@/lib/paraglide/messages'

const headings = new Map<DiscoverList, () => string>([
  [DiscoverList.TRENDING, () => m.discover_trending()],
  [DiscoverList.POPULAR_MOVIES, () => m.discover_popular_movies()],
  [DiscoverList.POPULAR_SERIES, () => m.discover_popular_series()],
  [DiscoverList.UPCOMING_MOVIES, () => m.discover_upcoming_movies()],
])

/** A row's heading, or nothing for a list this client does not know. */
export const discoverHeading = (list: DiscoverList) => headings.get(list)?.()
