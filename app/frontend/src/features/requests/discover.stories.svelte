<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubDiscover } from '@storybook-helpers/discover-stub'
  import type { DiscoverRowInit } from '@storybook-helpers/discover-stub'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { link } from '@storybook/sveltekit/navigation.mock'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
  import { DiscoverList } from '@/gen/armadarr/v1/requests_pb'

  import Discover from './discover.svelte'

  const { Story } = defineMeta({ component: Discover, parameters: { layout: 'fullscreen' }, title: 'Features/Requests/Discover' })

  const movie = (tmdbId: number, name: string, year: number, extra = {}) => ({ kind: LibraryMediaKind.MOVIE, name, tmdbId, year, ...extra })
  const series = (tmdbId: number, name: string, year: number, extra = {}) => ({ kind: LibraryMediaKind.SERIES, name, tmdbId, year, ...extra })

  // Movie 693134 is in the catalog and movie 696506 has a request waiting, so both rows that list them badge them the same.
  const dune = movie(693_134, 'Dune: Part Two', 2024, { availability: LibraryAvailability.AVAILABLE, inLibrary: true })
  const mickey = movie(696_506, 'Mickey 17', 2025, { requested: true })

  const rows: DiscoverRowInit[] = [
    {
      list: DiscoverList.TRENDING,
      titles: [dune, mickey, series(95_396, 'Severance', 2022), series(90_228, 'Dune: Prophecy', 2024)],
    },
    { list: DiscoverList.POPULAR_MOVIES, titles: [mickey, movie(558_449, 'Gladiator II', 2024), movie(402_431, 'Wicked', 2024)] },
    {
      list: DiscoverList.POPULAR_SERIES,
      titles: [series(100_088, 'The Last of Us', 2023), series(194_764, 'The Penguin', 2024), series(126_308, 'Shōgun', 2024)],
    },
    { list: DiscoverList.UPCOMING_MOVIES, titles: [movie(1_170_608, 'Avengers: Doomsday', 2026), movie(1_003_596, 'Fantastic Four', 2025)] },
  ]

  const empty = stubDiscover({ discover: rows.map((row) => ({ ...row, titles: [] })) })
  const listing = stubDiscover({ discover: rows })
  let readings = 0
  const failing = stubDiscover({
    discover: rows,
    listDiscover: () => {
      readings += 1
      if (readings === 1) {
        throw new ConnectError('the provider is not answering', Code.Unavailable)
      }
    },
  })

  const headings = (canvas: ReturnType<typeof within>) =>
    canvas.getAllByRole('heading', { level: 2 }).map((heading: HTMLElement) => heading.textContent)
  const posters = (row: ReturnType<typeof within>) => row.getAllByRole('link').map((poster: HTMLElement) => poster.getAttribute('href'))
</script>

<Story name="Rows" asChild globals={desktop} beforeEach={() => listing.reset()}>
  <Discover client={listing.client} />
</Story>

<Story name="Rows on a phone" asChild globals={phone} beforeEach={() => listing.reset()}>
  <Discover client={listing.client} />
</Story>

<Story
  name="Four rows in provider order"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { level: 1, name: 'Discover' })).toBeVisible()
    await waitFor(() => expect(headings(canvas)).toEqual(['Trending', 'Popular movies', 'Popular series', 'Upcoming movies']))
    // The page searches from the top bar and asks for nothing but the four rows.
    await expect(canvas.queryByRole('textbox')).toBeNull()
    await expect(listing.listDiscover).toHaveBeenCalledTimes(1)
    await expect(canvasElement.textContent).not.toMatch(/tmdb/i)

    await expect(posters(within(canvas.getByRole('region', { name: 'Trending' })))).toEqual([
      '/movie/693134',
      '/movie/696506',
      '/tv/95396',
      '/tv/90228',
    ])
    await expect(posters(within(canvas.getByRole('region', { name: 'Popular movies' })))).toEqual(['/movie/696506', '/movie/558449', '/movie/402431'])
    await expect(posters(within(canvas.getByRole('region', { name: 'Popular series' })))).toEqual(['/tv/100088', '/tv/194764', '/tv/126308'])
    await expect(posters(within(canvas.getByRole('region', { name: 'Upcoming movies' })))).toEqual(['/movie/1170608', '/movie/1003596'])
  }}
>
  <Discover client={listing.client} />
</Story>

<Story
  name="Library and Requested badges"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const trending = within(await canvas.findByRole('region', { name: 'Trending' }))

    // The catalog title carries its availability, the title with a waiting request says Requested, and the rest carry nothing.
    const duneCard = trending.getByRole('link', { name: /Dune: Part Two/ })
    await expect(within(duneCard).getByRole('img', { name: 'Available' })).toBeVisible()
    const mickeyCard = trending.getByRole('link', { name: /Mickey 17/ })
    await expect(within(mickeyCard).getByRole('img', { name: 'Requested' })).toBeVisible()
    await expect(within(trending.getByRole('link', { name: /Severance/ })).queryByRole('img')).toBeNull()

    // Selecting a poster opens its title page.
    await expect(mickeyCard).toHaveAttribute('href', '/movie/696506')
    await userEvent.click(mickeyCard)
    await expect(link).toHaveBeenCalledWith('/movie/696506', expect.anything())
  }}
>
  <Discover client={listing.client} />
</Story>

<Story
  name="Rows could not be read"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    readings = 0
    failing.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('Discover could not be read.')).toBeVisible()
    await expect(canvas.getByText('Something went wrong. the provider is not answering')).toBeVisible()
    await expect(canvas.queryByRole('region')).toBeNull()

    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('region', { name: 'Trending' })).toBeVisible()
    await expect(canvas.queryByText('Discover could not be read.')).toBeNull()
    await expect(failing.listDiscover).toHaveBeenCalledTimes(2)
  }}
>
  <Discover client={failing.client} />
</Story>

<Story
  name="Empty Discover shelves keep their headings"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => empty.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    for (const name of ['Trending', 'Popular movies', 'Popular series', 'Upcoming movies']) {
      const shelf = within(await canvas.findByRole('region', { name }))
      await expect(shelf.getByText('No titles in this list.')).toBeVisible()
      await expect(shelf.queryByRole('link')).toBeNull()
    }
  }}
>
  <Discover client={empty.client} />
</Story>
