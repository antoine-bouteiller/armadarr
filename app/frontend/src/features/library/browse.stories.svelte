<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { desktop } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/addon-svelte-csf'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import { LibraryAvailability, SeriesStatus } from '@/gen/armadarr/v1/library_pb'

  import MovieGrid from './movie-grid.svelte'
  import SeriesGrid from './series-grid.svelte'

  const { Story } = defineMeta({ component: MovieGrid, parameters: { layout: 'fullscreen' }, title: 'Features/Library/Browse' })

  const movie = (id: number, title: string, year: number, missing: boolean) => ({
    summary: { hasFile: !missing, id, missing, posterPath: '', title, year },
  })
  const series = (id: number, title: string, year: number, status: SeriesStatus, availability: LibraryAvailability) => ({
    summary: { availability, id, posterPath: '', status, title, year },
  })

  const movies = [
    movie(1, 'Dune: Part Two', 2024, false),
    movie(2, 'Mickey 17', 2025, true),
    movie(3, 'Past Lives', 2023, false),
    movie(4, 'Wicked', 2024, false),
  ]
  const shows = [
    series(1, 'Severance', 2022, SeriesStatus.CONTINUING, LibraryAvailability.PARTIAL),
    series(2, 'Arcane', 2021, SeriesStatus.ENDED, LibraryAvailability.AVAILABLE),
    series(3, 'Dark', 2017, SeriesStatus.ENDED, LibraryAvailability.AVAILABLE),
    series(4, 'Pluribus', 2025, SeriesStatus.CONTINUING, LibraryAvailability.MISSING),
    series(5, 'Andor', 2022, SeriesStatus.UPCOMING, LibraryAvailability.UPCOMING),
  ]

  const movieBrowse = stubLibrary({ movies })
  const noMissing = stubLibrary({ movies: [movie(1, 'Dune: Part Two', 2024, false)] })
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
    await expect(canvas.getAllByRole('link')).toHaveLength(4)
    await expect(cardOf(canvas, 'Dune: Part Two')).toHaveAttribute('href', '/movies/1')
    await expect(within(cardOf(canvas, 'Past Lives')).getByText('2023')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Missing 1' }))
    const links = canvas.getAllByRole('link')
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
    await expect(canvas.queryByRole('link')).toBeNull()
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
    await expect(severance).toHaveAttribute('href', '/series/1')
    await expect(within(severance).getByText('2022 · Continuing')).toBeVisible()
    await expect(within(severance).getByRole('img', { name: 'Partial' })).toBeVisible()
    await expect(within(cardOf(canvas, 'Arcane')).getByText('2021 · Ended')).toBeVisible()
    await expect(within(cardOf(canvas, 'Arcane')).getByRole('img', { name: 'Available' })).toBeVisible()
    await expect(within(cardOf(canvas, 'Pluribus')).getByRole('img', { name: 'Missing' })).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Available 2' }))
    await expect(canvas.getAllByRole('link').map((link) => link.textContent)).toEqual([
      expect.stringContaining('Arcane'),
      expect.stringContaining('Dark'),
    ])
    await userEvent.click(canvas.getByRole('button', { name: 'Partial 1' }))
    await expect(canvas.getAllByRole('link')).toHaveLength(1)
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
    await expect(await canvas.findByText('the library is busy')).toBeVisible()
    await expect(canvas.queryByRole('link')).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(canvas.getAllByRole('link')).toHaveLength(5))
    await expect(failing.listSeries).toHaveBeenCalledTimes(2)
  }}
>
  <SeriesGrid client={failing.client} />
</Story>
