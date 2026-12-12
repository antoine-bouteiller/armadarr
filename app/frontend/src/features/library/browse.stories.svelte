<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { desktop } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { LibraryAvailability, SeriesStatus } from '@/gen/armadarr/v1/library_pb'

  import MovieGrid from './movie-grid.svelte'
  import SeriesGrid from './series-grid.svelte'

  const { Story } = defineMeta({ component: MovieGrid, parameters: { layout: 'fullscreen' }, title: 'Features/Library/Browse' })

  const movie = (id: number, title: string, year: number, missing: boolean, tmdbId: number) => ({
    summary: { hasFile: !missing, id, missing, posterPath: '', title, tmdbId, year },
  })
  const series = (id: number, title: string, year: number, status: SeriesStatus, availability: LibraryAvailability, tmdbId: number) => ({
    summary: { availability, id, posterPath: '', status, title, tmdbId, year },
  })

  const movies = [
    movie(1, 'Dune: Part Two', 2024, false, 693_134),
    movie(2, 'Mickey 17', 2025, true, 696_506),
    movie(3, 'Past Lives', 2023, false, 666_277),
    movie(4, 'Wicked', 2024, false, 402_431),
  ]
  const shows = [
    series(1, 'Severance', 2022, SeriesStatus.CONTINUING, LibraryAvailability.PARTIAL, 95_396),
    series(2, 'Arcane', 2021, SeriesStatus.ENDED, LibraryAvailability.AVAILABLE, 94_605),
    series(3, 'Dark', 2017, SeriesStatus.ENDED, LibraryAvailability.AVAILABLE, 70_523),
    series(4, 'Pluribus', 2025, SeriesStatus.CONTINUING, LibraryAvailability.MISSING, 211_037),
    series(5, 'Andor', 2022, SeriesStatus.UPCOMING, LibraryAvailability.UPCOMING, 83_867),
  ]

  const movieBrowse = stubLibrary({ movies })
  const noMissing = stubLibrary({ movies: [movie(1, 'Dune: Part Two', 2024, false, 693_134)] })
  const seriesBrowse = stubLibrary({ series: shows })
  let listings = 0
  const failing = stubLibrary({
    overrides: {
      listSeries: () => {
        listings += 1
        if (listings === 1) {
          throw new ConnectError('the library is busy', Code.Unavailable)
        }
      },
    },
    series: shows,
  })

  const cardOf = (canvas: ReturnType<typeof within>, title: string) => canvas.getByRole('link', { name: new RegExp(title) })
  // Add movie and Add series are links too, so the posters are the links that do not open Discover.
  const posters = (canvas: ReturnType<typeof within>) =>
    canvas.queryAllByRole('link').filter((link: HTMLElement) => link.getAttribute('href') !== '/discover')
</script>

<Story name="Movies" asChild globals={desktop} beforeEach={() => movieBrowse.reset()}>
  <MovieGrid client={movieBrowse.client} />
</Story>

<Story name="Series" asChild globals={desktop} beforeEach={() => seriesBrowse.reset()}>
  <SeriesGrid client={seriesBrowse.client} />
</Story>

<Story
  name="Movies counts and Missing filter"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => movieBrowse.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const all = await canvas.findByRole('button', { name: 'All 4' })
    await expect(all).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'Missing 1' })).toHaveAttribute('aria-pressed', 'false')
    await expect(posters(canvas)).toHaveLength(4)
    await expect(cardOf(canvas, 'Dune: Part Two')).toHaveAttribute('href', '/movie/693134')
    await expect(within(cardOf(canvas, 'Past Lives')).getByText('2023')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Missing 1' }))
    const links = posters(canvas)
    await expect(links).toHaveLength(1)
    await expect(links[0]).toHaveTextContent('Mickey 17')
    await expect(within(links[0] as HTMLElement).getByRole('img', { name: 'Missing' })).toBeVisible()
    await expect(movieBrowse.listMovies).toHaveBeenCalledTimes(1)
  }}
>
  <MovieGrid client={movieBrowse.client} />
</Story>

<Story
  name="Movies without a missing one"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => noMissing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Missing 0' }))
    await expect(canvas.getByRole('heading', { name: 'Nothing is missing' })).toBeVisible()
    await expect(posters(canvas)).toHaveLength(0)
  }}
>
  <MovieGrid client={noMissing.client} />
</Story>

<Story
  name="Series counts and availability filter"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => seriesBrowse.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('button', { name: 'All 5' })).toHaveAttribute('aria-pressed', 'true')
    await expect(canvas.getByRole('button', { name: 'Available 2' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Partial 1' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Missing 1' })).toBeVisible()

    // The caption holds the year and whether the series ended. The badge holds its availability.
    const severance = cardOf(canvas, 'Severance')
    await expect(severance).toHaveAttribute('href', '/tv/95396')
    await expect(within(severance).getByText('2022 · Continuing')).toBeVisible()
    await expect(within(severance).getByRole('img', { name: 'Partial' })).toBeVisible()
    await expect(within(cardOf(canvas, 'Arcane')).getByText('2021 · Ended')).toBeVisible()
    await expect(within(cardOf(canvas, 'Arcane')).getByRole('img', { name: 'Available' })).toBeVisible()
    await expect(within(cardOf(canvas, 'Pluribus')).getByRole('img', { name: 'Missing' })).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Available 2' }))
    await expect(posters(canvas).map((link: HTMLElement) => link.textContent)).toEqual([
      expect.stringContaining('Arcane'),
      expect.stringContaining('Dark'),
    ])
    await userEvent.click(canvas.getByRole('button', { name: 'Partial 1' }))
    await expect(posters(canvas)).toHaveLength(1)
    await expect(canvas.getByRole('link', { name: /Severance/ })).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Missing 1' }))
    await expect(canvas.getByRole('link', { name: /Pluribus/ })).toBeVisible()
  }}
>
  <SeriesGrid client={seriesBrowse.client} />
</Story>

<Story
  name="Listing fails"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    listings = 0
    failing.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('Something went wrong. the library is busy')).toBeVisible()
    await expect(posters(canvas)).toHaveLength(0)
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(posters(canvas)).toHaveLength(5))
    await expect(failing.listSeries).toHaveBeenCalledTimes(2)
  }}
>
  <SeriesGrid client={failing.client} />
</Story>

<Story
  name="Add movie opens Discover"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => movieBrowse.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Add movie' })).toHaveAttribute('href', '/discover')
  }}
>
  <MovieGrid client={movieBrowse.client} />
</Story>

<Story
  name="Add series opens Discover"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => seriesBrowse.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Add series' })).toHaveAttribute('href', '/discover')
  }}
>
  <SeriesGrid client={seriesBrowse.client} />
</Story>
