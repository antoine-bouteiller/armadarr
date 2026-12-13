<script module lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect'
  import { stubGrabbing } from '@storybook-helpers/grabbing-stub'
  import LibraryBlock from '@storybook-helpers/library-block.svelte'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { IndexerFailure } from '@/gen/armadarr/v1/indexers_pb'

  const { Story } = defineMeta({ component: LibraryBlock, parameters: { layout: 'fullscreen' }, title: 'Features/Library/Interactive search' })

  const movieId = 97
  const seriesId = 42
  const first = 51
  const second = 61
  const third = 71
  const acrossSeasons = 83
  const replacedEpisode = 84
  const library = stubLibrary({
    movies: [{ summary: { id: movieId, title: 'Arrival', year: 2016 } }],
    series: [
      {
        seasons: [
          {
            episodes: [
              { id: first, number: 1, title: 'First' },
              { id: second, number: 2, title: 'Second' },
              { id: third, number: 3, title: 'Third' },
            ],
            number: 1,
            selected: true,
          },
          { episodes: [{ id: acrossSeasons, number: 3, title: 'Original title' }], number: 2 },
        ],
        summary: { id: seriesId, title: 'Example show' },
      },
    ],
  })

  const unchanged = { indexerName: 'Fixture indexer', matchesTarget: true, quality: 'WEBDL-1080p', qualityAllowed: true, seeders: 0n }
  const invalid = {
    ...unchanged,
    handle: 'invalid-quality',
    quality: 'HDTV-720p',
    qualityAllowed: false,
    reasons: ['quality_not_allowed'],
    releaseTitle: 'Disallowed quality',
    score: 80n,
  }
  const ready = {
    ...unchanged,
    alsoListedBy: ['Mirror indexer'],
    handle: 'ready',
    matchedFormats: [{ name: 'Atmos', value: 40 }],
    releaseTitle: 'Eligible',
    score: 40n,
  }
  const wrong = { ...unchanged, handle: 'unknown', matchesTarget: false, reasons: ['wrong_or_unmatched'], releaseTitle: 'Unparseable release' }
  const movie = stubGrabbing({ offers: [invalid, ready] }, ({ handle }) =>
    handle === invalid.handle
      ? { result: { case: 'updatedOffer', value: { ...invalid, handle: 'updated', reasons: ['quality_not_allowed', 'blocklisted'] } } }
      : { result: { case: 'downloadId', value: 'movie-download' } }
  )
  const named = {
    ...wrong,
    handle: 'named-episode',
    matchedMedia: { case: 'episodes' as const, value: { episodeIds: [acrossSeasons] } },
    releaseTitle: 'Example.Show.S02E03.1080p.WEB-DL',
    suggestedEpisodeIds: [acrossSeasons],
  }
  const freshNamed = {
    ...named,
    handle: 'fresh-named-episode',
    matchedMedia: { case: 'episodes' as const, value: { episodeIds: [replacedEpisode] } },
    suggestedEpisodeIds: [replacedEpisode],
  }
  const season = stubGrabbing({
    offers: [
      {
        ...wrong,
        handle: 'wrong-pack',
        matchedMedia: { case: 'episodes', value: { episodeIds: [acrossSeasons] } },
        releaseTitle: 'Example.Show.S02.1080p.WEB-DL',
      },
    ],
  })
  const stale = stubGrabbing({ offers: [freshNamed] })
  const episode = stubGrabbing({ offers: [wrong] })
  const expired = stubGrabbing({ offers: [invalid, { ...ready, handle: 'fresh-ready' }] })
  const unavailable = stubGrabbing({ offers: [] })
  const busy = stubGrabbing({ offers: [invalid, ready] })
  const slow = stubGrabbing({ offers: [ready] })
  let lastIndexer = Promise.withResolvers<void>()

  const open = async (canvas: ReturnType<typeof within>, name = 'Interactive search') => {
    await userEvent.click(await canvas.findByRole('button', { name }))
    return within(await canvas.findByRole('dialog'))
  }
  const noDelete = () => undefined
</script>

<Story
  name="Filter and review a changed rejection"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    movie.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await open(canvas)
    await expect(await dialog.findByText('1 release shown · 1 hidden by quality')).toBeVisible()
    await expect(dialog.queryByText(invalid.releaseTitle)).toBeNull()
    const formats = dialog.getByRole('tooltip', { hidden: true })
    await expect(formats).not.toBeVisible()
    await userEvent.hover(dialog.getByRole('button', { name: /^40/ }))
    await expect(formats).toHaveTextContent('Atmos +40')
    await expect(formats).toBeVisible()
    await expect(dialog.getByText('Fixture indexer, Mirror indexer')).toBeVisible()
    await expect(dialog.getByRole('img', { name: 'Seeders: 0' })).toHaveTextContent('0')
    await expect(dialog.getByRole('img', { name: 'Leechers: unknown' })).toHaveTextContent('—')
    await expect(movie.grab).not.toHaveBeenCalled()

    await userEvent.click(dialog.getByRole('checkbox', { name: 'Hide invalid quality' }))
    await expect(movie.search.mock.calls.map(([request]) => request)).toMatchObject([{ target: { case: 'movieId', value: movieId } }])
    const grab = () => dialog.getByRole('button', { name: 'Grab anyway: Disallowed quality' })
    await userEvent.click(grab())
    await expect(await dialog.findByRole('alert')).toHaveTextContent('Nothing was added.')
    await expect(dialog.getByText('This release is blocklisted.')).toBeVisible()
    await expect(dialog.queryByRole('button', { name: 'Confirm grab' })).toBeNull()
    await expect(movie.grab.mock.calls.map(([request]) => request)).toMatchObject([
      { acknowledgedReasons: ['quality_not_allowed'], handle: invalid.handle },
    ])
    await userEvent.click(grab())
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(movie.grab).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ acknowledgedReasons: ['quality_not_allowed', 'blocklisted'], handle: 'updated' })
    )
  }}
>
  <LibraryBlock client={library.client} grabbing={movie.client} id={movieId} kind="movie" ondeleted={noDelete} profiles={library.profiles} />
  <Toaster />
</Story>

<Story
  name="Correct a season result with exact episode IDs"
  asChild
  globals={phone}
  beforeEach={() => {
    library.reset()
    season.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await open(canvas, 'Interactive search for Season 1')
    await userEvent.click(await dialog.findByRole('button', { name: 'Review match: Example.Show.S02.1080p.WEB-DL' }))
    const confirm = dialog.getByRole('button', { name: 'Confirm grab' })
    await expect(confirm).toBeDisabled()
    await expect(season.grab).not.toHaveBeenCalled()
    await userEvent.click(dialog.getByRole('checkbox', { name: /S01E02/ }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /S02E03/ }))
    await userEvent.click(confirm)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(season.search.mock.calls.map(([request]) => request)).toMatchObject([
      { target: { case: 'season', value: { seasonNumber: 1, seriesId } } },
    ])
    await expect(season.grab.mock.calls.map(([request]) => request)).toMatchObject([
      {
        acknowledgedReasons: ['wrong_or_unmatched'],
        correction: { case: 'episodes', value: { episodeIds: [second, acrossSeasons] } },
        handle: 'wrong-pack',
      },
    ])
  }}
>
  <LibraryBlock client={library.client} grabbing={season.client} id={seriesId} kind="series" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="Refresh a stale named episode from another season before confirming again"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    stale.reset()
    stale.search.mockResolvedValueOnce({ offers: [named] })
    stale.grab.mockImplementationOnce(() => {
      library.series[0]!.seasons[1]!.episodes[0]!.id = replacedEpisode
      library.series[0]!.seasons[1]!.episodes[0]!.title = 'Refreshed title'
      throw new ConnectError('Search again to confirm the current library match.', Code.Aborted)
    })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await open(canvas, 'Interactive search for Season 1')
    const review = () => dialog.findByRole('button', { name: `Review match: ${named.releaseTitle}` })
    await userEvent.click(await review())
    await expect(dialog.getByRole('checkbox', { name: 'S02E03 · Original title' })).toBeChecked()
    await expect(dialog.getByText('This release does not match the search target.')).toBeVisible()
    await expect(stale.grab).not.toHaveBeenCalled()
    await userEvent.click(dialog.getByRole('button', { name: 'Confirm grab' }))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('Search again to confirm the current library match.')

    const answer = Promise.withResolvers<Awaited<ReturnType<typeof library.getSeries>>>()
    library.getSeries.mockImplementationOnce(() => answer.promise)
    await userEvent.click(dialog.getByRole('button', { name: 'Search again' }))
    await waitFor(() => expect(library.getSeries).toHaveBeenCalledTimes(2))
    await expect(dialog.queryByRole('button', { name: `Review match: ${named.releaseTitle}` })).toBeNull()
    answer.resolve({ series: library.series[0]! })

    await userEvent.click(await review())
    await expect(dialog.queryByRole('checkbox', { name: 'S02E03 · Original title' })).toBeNull()
    await expect(dialog.getByRole('checkbox', { name: 'S02E03 · Refreshed title' })).toBeChecked()
    await expect(stale.grab).toHaveBeenCalledTimes(1)
    await userEvent.click(dialog.getByRole('button', { name: 'Confirm grab' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(stale.grab.mock.calls.map(([request]) => request)).toMatchObject([
      { acknowledgedReasons: ['wrong_or_unmatched'], correction: { case: 'episodes', value: { episodeIds: [83] } }, handle: 'named-episode' },
      { acknowledgedReasons: ['wrong_or_unmatched'], correction: { case: 'episodes', value: { episodeIds: [84] } }, handle: 'fresh-named-episode' },
    ])
  }}
>
  <LibraryBlock client={library.client} grabbing={stale.client} id={seriesId} kind="series" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="Correct an episode result without losing the confirmation on a destination error"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    episode.reset()
    episode.grab.mockImplementationOnce(() => {
      throw new ConnectError(
        'The download destination or release is unavailable. Check the default download client and Issues.',
        Code.FailedPrecondition
      )
    })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: /^Season 1/ }))
    const dialog = await open(canvas, 'Interactive search for S01E02')
    await userEvent.click(await dialog.findByRole('button', { name: 'Review match: Unparseable release' }))
    await expect(dialog.getByRole('heading', { name: 'Use the searched episode?' })).toBeVisible()
    await expect(dialog.getByText('Link this download to Example show · S01E02 · Second.')).toBeVisible()
    const confirm = dialog.getByRole('button', { name: 'Confirm grab' })
    await userEvent.click(confirm)
    await expect(await dialog.findByRole('alert')).toHaveTextContent('The download destination or release is unavailable.')
    await expect(dialog.queryByRole('button', { name: 'Search again' })).toBeNull()
    await userEvent.click(confirm)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(episode.search.mock.calls.map(([request]) => request)).toMatchObject([{ target: { case: 'episodeId', value: second } }])
    const request = {
      acknowledgedReasons: ['wrong_or_unmatched'],
      correction: { case: 'episodes', value: { episodeIds: [second] } },
      handle: 'unknown',
    }
    await expect(episode.grab.mock.calls.map(([request]) => request)).toMatchObject([request, request])
  }}
>
  <LibraryBlock client={library.client} grabbing={episode.client} id={seriesId} kind="series" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="Expired results require a new search and reset the filter"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    expired.reset()
    expired.search.mockResolvedValueOnce({ offers: [invalid, ready] })
    expired.grab.mockImplementationOnce(() => {
      throw new ConnectError('These results expired. Search again.', Code.NotFound)
    })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await open(canvas)
    await userEvent.click(await dialog.findByRole('checkbox', { name: 'Hide invalid quality' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Grab: Eligible' }))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('These results expired.')
    await expect(dialog.queryByRole('button', { name: 'Grab: Eligible' })).toBeNull()
    await userEvent.click(dialog.getByRole('button', { name: 'Search again' }))
    await expect(await dialog.findByText('1 release shown · 1 hidden by quality')).toBeVisible()
    await expect(dialog.getByRole('checkbox', { name: 'Hide invalid quality' })).toBeChecked()
    await expect(expired.grab).toHaveBeenCalledTimes(1)
    await userEvent.click(dialog.getByRole('button', { name: 'Grab: Eligible' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(expired.grab.mock.calls.map(([request]) => request.handle)).toEqual(['ready', 'fresh-ready'])
  }}
>
  <LibraryBlock client={library.client} grabbing={expired.client} id={movieId} kind="movie" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="Retry after every indexer fails, distinct from a successful empty search"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    unavailable.reset()
    unavailable.search.mockImplementationOnce(() => {
      throw new ConnectError('No indexer could complete the search. Try again.', Code.Unavailable)
    })
  }}
  play={async ({ canvasElement }) => {
    const dialog = await open(within(canvasElement))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('No indexer could complete the search.')
    await expect(dialog.queryByText('No releases found from available indexers.')).toBeNull()
    await userEvent.click(dialog.getByRole('button', { name: 'Search again' }))
    await expect(await dialog.findByText('No releases found from available indexers.')).toBeVisible()
    await expect(dialog.queryByRole('alert')).toBeNull()
  }}
>
  <LibraryBlock client={library.client} grabbing={unavailable.client} id={movieId} kind="movie" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="Indexer progress shows which indexers are still searching"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    slow.reset()
    lastIndexer = Promise.withResolvers<void>()
    slow.progress.mockImplementationOnce(async function* () {
      yield {
        event: {
          case: 'started',
          value: {
            indexers: [
              { id: 1, name: 'Alpha' },
              { id: 2, name: 'Beta' },
              { id: 3, name: 'Gamma' },
            ],
          },
        },
      }
      yield { event: { case: 'indexerSearched', value: { indexerId: 1 } } }
      yield { event: { case: 'indexerSearched', value: { failure: IndexerFailure.UNREACHABLE, indexerId: 2 } } }
      await lastIndexer.promise
      yield { event: { case: 'indexerSearched', value: { indexerId: 3 } } }
    })
  }}
  play={async ({ canvasElement }) => {
    const dialog = await open(within(canvasElement))
    const row = (name: string) => dialog.getByText(name).closest('li')
    await expect(await dialog.findByText('2 of 3 indexers answered')).toBeVisible()
    await expect(row('Alpha')).toHaveTextContent('Answered')
    await expect(row('Beta')).toHaveTextContent('Unreachable')
    await expect(row('Gamma')).toHaveTextContent('Searching…')
    lastIndexer.resolve()
    await expect(await dialog.findByRole('button', { name: 'Grab: Eligible' })).toBeVisible()
    await expect(dialog.getByText('Releases from these indexers are missing:')).toBeVisible()
    await expect(row('Beta')).toHaveTextContent('Unreachable')
    await expect(dialog.queryByText('Alpha')).toBeNull()
  }}
>
  <LibraryBlock client={library.client} grabbing={slow.client} id={movieId} kind="movie" ondeleted={noDelete} profiles={library.profiles} />
</Story>

<Story
  name="A busy handle keeps the results and allows a retry"
  asChild
  globals={desktop}
  beforeEach={() => {
    library.reset()
    busy.reset()
    busy.grab.mockImplementationOnce(() => {
      throw new ConnectError('This release is being grabbed. Try again shortly.', Code.Unavailable)
    })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await open(canvas)
    const grab = await dialog.findByRole('button', { name: 'Grab: Eligible' })
    await userEvent.click(grab)
    await expect(await dialog.findByRole('alert')).toHaveTextContent('This release is being grabbed.')
    await expect(dialog.queryByRole('button', { name: 'Search again' })).toBeNull()
    await expect(grab).toBeEnabled()
    await userEvent.click(grab)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(busy.search).toHaveBeenCalledTimes(1)
    await expect(busy.grab).toHaveBeenCalledTimes(2)
  }}
>
  <LibraryBlock client={library.client} grabbing={busy.client} id={movieId} kind="movie" ondeleted={noDelete} profiles={library.profiles} />
  <Toaster />
</Story>
