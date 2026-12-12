<script module lang="ts">
  import { goto, replaceState } from '$app/navigation'
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { Code, ConnectError } from '@connectrpc/connect'
  import { dayFromNow, stubLibrary } from '@storybook-helpers/library-stub'
  import type { SeriesInit } from '@storybook-helpers/library-stub'
  import { stubRequests } from '@storybook-helpers/requests-stub'
  import type { TitleViewInit } from '@storybook-helpers/requests-stub'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { setAfterNavigate } from '@storybook/sveltekit/navigation.mock'
  import { expect, mocked, userEvent, waitFor, within } from 'storybook/test'
  import { tick } from 'svelte'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { LibraryAvailability, LibraryMediaKind, MovieSchema, SeriesSchema, SeriesStatus, SeriesType } from '@/gen/armadarr/v1/library_pb'
  import { TitleReleaseType, TitleSeasonState } from '@/gen/armadarr/v1/requests_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { setLocale } from '@/lib/paraglide/runtime'

  import TitlePage from './title-page.svelte'
  import TitleRedirect from './title-redirect.svelte'

  const { Story } = defineMeta({ component: TitlePage, parameters: { layout: 'fullscreen' }, title: 'Features/Requests/Title page' })

  const { NOT_WANTED, REQUESTED, SELECTED } = TitleSeasonState

  const severancePath = '/mnt/media/library/series/Severance (2022) {tvdb-371980}'
  const episode = (id: number, number: number, title: string, airedDays: number, fileId = 0) => ({
    airedAt: dayFromNow(airedDays),
    fileId,
    id,
    missing: fileId === 0,
    number,
    title,
  })
  // Seasons 1 and 2 are selected. Season 3 is announced without an episode or an air date.
  const severance: SeriesInit = {
    originalLanguage: 'en',
    overview: 'Mark leads a team of office workers whose memories have been surgically divided between their work and personal lives.',
    path: severancePath,
    qualityProfileId: 1,
    runtimeMinutes: 50,
    seasons: [
      { availability: LibraryAvailability.AVAILABLE, episodes: [episode(11, 1, 'Good News About Hell', -400)], number: 1, selected: true },
      { availability: LibraryAvailability.PARTIAL, episodes: [episode(21, 1, 'Hello, Ms. Cobel', -30)], number: 2, selected: true },
      { availability: LibraryAvailability.UNSPECIFIED, episodes: [], number: 3, selected: false },
    ],
    seriesType: SeriesType.STANDARD,
    summary: {
      availability: LibraryAvailability.PARTIAL,
      id: 1,
      posterPath: '',
      status: SeriesStatus.CONTINUING,
      title: 'Severance',
      tmdbId: 95_396,
      year: 2022,
    },
    tmdbId: 95_396,
    tmdbOriginalLanguage: 'en',
    tmdbRating: { score: 8.4, votes: 2174 },
    tvdbId: 371_980,
  }

  // TMDB lists seasons 1 to 3, and TVDB, which the page follows, lists 1 and 2.
  const lastOfUs: TitleViewInit = {
    cast: [{ character: 'Joel Miller', name: 'Pedro Pascal' }],
    certification: 'TV-MA',
    details: { firstAirDate: '2023-01-15', status: 'Returning Series', tvdbId: 392_256 },
    genres: ['Drama'],
    kind: LibraryMediaKind.SERIES,
    name: 'The Last of Us',
    originalLanguage: 'en',
    overview: 'Twenty years after modern civilization has been destroyed, Joel is hired to smuggle Ellie out of an oppressive quarantine zone.',
    rating: 8.6,
    requested: true,
    seasons: [
      { episodeCount: 9, number: 1, state: NOT_WANTED },
      { episodeCount: 7, nextAirDate: '2027-01-15', number: 2, state: REQUESTED },
    ],
    tmdbId: 100_088,
    votes: 6200,
    year: 2023,
  }
  const lastOfUsLibrary: SeriesInit = {
    originalLanguage: 'en',
    path: '/mnt/usb/series/The Last of Us (2023) {tvdb-392256}',
    qualityProfileId: 2,
    seasons: [
      { availability: LibraryAvailability.MISSING, episodes: [episode(31, 1, 'When You’re Lost in the Darkness', -900)], number: 1, selected: true },
      { availability: LibraryAvailability.UNSPECIFIED, episodes: [], number: 2, selected: false },
    ],
    seriesType: SeriesType.STANDARD,
    summary: {
      availability: LibraryAvailability.MISSING,
      id: 5,
      posterPath: '',
      status: SeriesStatus.CONTINUING,
      title: 'The Last of Us',
      tmdbId: 100_088,
      year: 2023,
    },
    tmdbId: 100_088,
    tmdbOriginalLanguage: 'en',
    tvdbId: 392_256,
  }
  // The add defaults hold the second root folder and the second profile, so a prefilled picker proves they were read.
  const defaults = { movie: { qualityProfileId: 2, rootFolderId: 2 }, series: { qualityProfileId: 2, rootFolderId: 4 } }

  const mickey: TitleViewInit = {
    certification: 'R',
    genres: ['Science Fiction', 'Comedy'],
    kind: LibraryMediaKind.MOVIE,
    name: 'Mickey 17',
    originalLanguage: 'en',
    overview: 'Mickey Barnes is expendable, and keeps being reprinted.',
    rating: 6.9,
    runtimeMinutes: 137,
    tmdbId: 696_506,
    votes: 2100,
    year: 2025,
  }

  const dune: TitleViewInit = {
    availability: LibraryAvailability.UNSPECIFIED,
    cast: Array.from({ length: 20 }, (_member, index) => ({ character: `Rôle ${index + 1}`, name: `Acteur ${index + 1}` })),
    certification: '12',
    crew: [
      { jobs: ['Director', 'Screenplay'], name: 'Denis Villeneuve' },
      { jobs: ['Screenplay'], name: 'Jon Spaihts' },
    ],
    details: {
      budget: 190_000_000n,
      companies: ['Legendary Pictures'],
      imdbId: 'tt15239678',
      productionCountries: ['US'],
      releaseDates: [
        { date: '2024-02-28', type: TitleReleaseType.THEATRICAL },
        { date: '2024-04-16', type: TitleReleaseType.DIGITAL },
      ],
      status: 'Released',
      trailerKey: 'Way9Dexny3w',
    },
    genres: ['Science-Fiction', 'Aventure'],
    kind: LibraryMediaKind.MOVIE,
    name: 'Dune : Deuxième partie',
    originalLanguage: 'en',
    overview: 'Paul Atreides s’unit aux Fremen.',
    rating: 8.2,
    recommendations: [
      { kind: LibraryMediaKind.MOVIE, name: 'Mickey 17', requested: true, tmdbId: 696_506, year: 2025 },
      { availability: LibraryAvailability.AVAILABLE, inLibrary: true, kind: LibraryMediaKind.MOVIE, name: 'Dune', tmdbId: 438_631, year: 2021 },
    ],
    runtimeMinutes: 167,
    similar: [{ kind: LibraryMediaKind.SERIES, name: 'Foundation', tmdbId: 93_740, year: 2021 }],
    tagline: 'Longue vie aux combattants.',
    tmdbId: 693_134,
    votes: 7311,
    year: 2024,
  }

  const published = stubLibrary({ series: [severance] })
  const publishedRequests = stubRequests({ library: published })
  const outside = stubLibrary({})
  const outsideRequests = stubRequests({ defaults, library: outside, titles: [lastOfUs] })
  const approving = stubLibrary({})
  const approvingRequests: ReturnType<typeof stubRequests> = stubRequests({
    defaults,
    library: approving,
    overrides: {
      createApprovedRequest: () => {
        approving.series.push(create(SeriesSchema, lastOfUsLibrary))
        const title = approvingRequests.titles.at(0)
        const season = title?.seasons.at(0)
        if (title !== undefined && season !== undefined) {
          title.inLibrary = true
          title.requested = false
          season.state = SELECTED
        }
      },
    },
    titles: [lastOfUs],
  })
  const more = stubLibrary({ series: [severance] })
  const moreRequests: ReturnType<typeof stubRequests> = stubRequests({
    library: more,
    overrides: {
      createApprovedRequest: () => {
        const season = more.series[0]?.seasons.find((candidate) => candidate.number === 3)
        if (season !== undefined) {
          season.selected = true
        }
      },
    },
  })
  const asking = stubLibrary({})
  const askingRequests: ReturnType<typeof stubRequests> = stubRequests({
    library: asking,
    overrides: {
      createRequest: () => {
        const season = askingRequests.titles.find((candidate) => candidate.tmdbId === 100_088)?.seasons.at(0)
        if (season !== undefined) {
          season.state = REQUESTED
        }
      },
    },
    titles: [lastOfUs],
  })
  const movies = stubLibrary({})
  const moviesRequests: ReturnType<typeof stubRequests> = stubRequests({
    library: movies,
    overrides: {
      createRequest: () => {
        const title = moviesRequests.titles.find((candidate) => candidate.tmdbId === 696_506)
        if (title !== undefined) {
          title.requested = true
        }
      },
    },
    titles: [mickey],
  })
  const libraryMickey = { summary: { id: 7, title: 'Mickey 17', tmdbId: 696_506 }, tmdbId: 696_506 }
  const staleLibrary = stubLibrary({})
  let failedRefresh = false
  const staleRequests: ReturnType<typeof stubRequests> = stubRequests({
    library: staleLibrary,
    overrides: {
      createApprovedRequest: () => {
        failedRefresh = true
        staleLibrary.movies.push(create(MovieSchema, libraryMickey))
        const [title] = staleRequests.titles
        if (title !== undefined) {
          title.inLibrary = true
        }
      },
      getTitle: () => {
        if (failedRefresh) {
          failedRefresh = false
          throw new ConnectError('TMDB is not answering', Code.Unavailable)
        }
      },
    },
    titles: [mickey],
  })
  let pendingRequest = Promise.withResolvers<void>()
  const slowRequests: ReturnType<typeof stubRequests> = stubRequests({
    overrides: {
      createRequest: async ({ seasons }) => {
        await pendingRequest.promise
        for (const season of slowRequests.titles[0]?.seasons ?? []) {
          if (seasons.includes(season.number)) {
            season.state = REQUESTED
          }
        }
      },
    },
    titles: [
      {
        ...lastOfUs,
        requested: false,
        seasons: [
          { number: 1, state: NOT_WANTED },
          { number: 2, state: NOT_WANTED },
        ],
      },
    ],
  })
  let pendingEligibility = Promise.withResolvers<void>()
  const changing = stubLibrary({ series: [severance] })
  const changingRequests: ReturnType<typeof stubRequests> = stubRequests({
    library: changing,
    overrides: {
      getTitle: async () => {
        if (changing.refreshTitle.mock.calls.length > 0) {
          await pendingEligibility.promise
        }
      },
    },
    titles: [
      {
        ...lastOfUs,
        inLibrary: true,
        seasons: [
          { number: 1, state: NOT_WANTED },
          { number: 2, state: NOT_WANTED },
        ],
        tmdbId: 95_396,
      },
    ],
  })
  const disappearingMovie = stubLibrary({ movies: [libraryMickey] })
  const disappearingMovieRequests = stubRequests({ library: disappearingMovie, titles: [mickey] })
  const disappearingSeries = stubLibrary({ series: [severance] })
  const disappearingSeriesRequests = stubRequests({ library: disappearingSeries, titles: [{ ...lastOfUs, tmdbId: 95_396 }] })
  const french = stubLibrary({})
  const frenchRequests = stubRequests({ library: french, titles: [dune] })
  let readings = 0
  const failing = stubLibrary({})
  const failingRequests = stubRequests({
    library: failing,
    overrides: {
      getTitle: () => {
        readings += 1
        if (readings === 1) {
          throw new ConnectError('TMDB is not answering', Code.Unavailable)
        }
      },
    },
    titles: [mickey],
  })
  const unknown = stubLibrary({})
  const unknownRequests = stubRequests({ library: unknown })
  const redirecting = stubLibrary({
    movies: [{ summary: { id: 1, title: 'Dune: Part Two', tmdbId: 693_134 }, tmdbId: 693_134 }],
    series: [severance],
  })

  let pendingRedirect = Promise.withResolvers<void>()
  let redirectRead = Promise.withResolvers<void>()
  const delayedLibrary = {
    ...redirecting.client,
    async getMovie(...args: Parameters<typeof redirecting.client.getMovie>) {
      redirectRead.resolve()
      await pendingRedirect.promise
      return redirecting.client.getMovie(...args)
    },
  }
  const duplicateCrew = stubRequests({
    titles: [
      {
        ...mickey,
        crew: [
          { jobs: ['Director'], name: 'Alex Martin' },
          { jobs: ['Writer'], name: 'Alex Martin' },
        ],
      },
    ],
  })

  type Library = ReturnType<typeof stubLibrary>
  type Requests = ReturnType<typeof stubRequests>

  const reset = (library: Library, requests: Requests) => () => {
    library.reset()
    requests.reset()
    mocked(goto).mockClear()
  }

  /** The requests a server handler received, oldest first. */
  const received = (handler: { mock: { calls: readonly (readonly unknown[])[] } }) => handler.mock.calls.map(([request]) => request)

  const openedFrom = (path: string, type: 'link' | 'popstate' = 'link') =>
    setAfterNavigate({ from: { params: {}, route: { id: null }, url: new URL(path, location.origin) }, type })

  const titlePath = '/movie/696506'

  const browserOpener = (path: string, title = titlePath, openerState: App.PageState = {}, replace = false) => {
    const initial = { state: history.state, url: location.href }
    const sync = () => {
      openedFrom(page.url.pathname + page.url.search, 'popstate')
      page.url = new URL(location.href)
      page.state = history.state ?? {}
    }
    const cleanup = () => {
      globalThis.removeEventListener('popstate', sync)
      history.replaceState(initial.state, '', initial.url)
      mocked(replaceState).mockReset()
      mocked(goto).mockReset()
    }
    history.replaceState(openerState, '', path)
    if (replace) {
      history.pushState({}, '', path)
      history.replaceState({}, '', title)
    } else {
      history.pushState({}, '', title)
    }
    page.url = new URL(location.href)
    page.state = {}
    openedFrom(path)
    mocked(replaceState).mockImplementation(async (url, state) => {
      history.replaceState(state, '', url)
      page.state = state
    })
    mocked(goto).mockImplementation(async (url, options) => {
      history[options?.replace || options?.replaceState ? 'replaceState' : 'pushState'](options?.state ?? {}, '', url)
      sync()
    })
    globalThis.addEventListener('popstate', sync)
    return cleanup
  }

  /** The dialog fades in, so its content is read once it shows. */
  const dialogOf = async (canvas: ReturnType<typeof within>, name: string) => {
    const dialog = await canvas.findByRole('dialog', { name })
    await waitFor(() => expect(dialog).toBeVisible())
    return within(dialog)
  }

  const noLibraryActions = async (canvas: ReturnType<typeof within>) => {
    await expect(canvas.queryByRole('button', { name: 'Refresh metadata' })).toBeNull()
    await expect(canvas.queryByRole('button', { name: 'Delete' })).toBeNull()
    await expect(canvas.queryByRole('button', { name: /^Interactive search/ })).toBeNull()
    await expect(canvas.queryByRole('button', { name: /^Remove / })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Settings' })).toBeNull()
    await expect(canvas.queryByRole('region', { name: 'Media' })).toBeNull()
  }

  const seasonNames = (canvas: ReturnType<typeof within>) =>
    canvas.getAllByText(/^(?:Season \d|Specials)$/).map((name: HTMLElement) => name.textContent)

  // A French page on either surface shows what TMDB told, in the person's locale.
  const frenchPlay =
    (requests: Requests, library: Library) =>
    async ({ canvasElement }: { canvasElement: HTMLElement }) => {
      const canvas = within(canvasElement)
      await expect(await canvas.findByRole('heading', { name: 'Dune : Deuxième partie' })).toBeVisible()
      await expect(requests.getTitle).toHaveBeenCalledTimes(1)
      await expect(received(requests.getTitle)).toMatchObject([{ kind: LibraryMediaKind.MOVIE, locale: 'fr', tmdbId: 693_134 }])

      await expect(canvas.getByText('12', { selector: '.cert' })).toBeVisible()
      await expect(canvas.getByText('Science-Fiction, Aventure')).toBeVisible()
      await expect(canvas.getByText('28 févr. 2024')).toBeVisible()
      await expect(canvas.getByText('Sortie en salles')).toBeVisible()

      // The director is listed once, with both of the jobs the person has.
      await expect(canvas.getAllByText('Denis Villeneuve')).toHaveLength(1)
      await expect(canvas.getByText('Réalisation, Scénario')).toBeVisible()

      const cast = within(canvas.getByRole('region', { name: 'Distribution' }))
      await expect(cast.getAllByText(/^Acteur \d+$/)).toHaveLength(20)
      await expect(cast.getByText('Rôle 1')).toBeVisible()

      await expect(canvas.getByRole('link', { name: 'Bande-annonce' })).toHaveAttribute('href', 'https://www.youtube.com/watch?v=Way9Dexny3w')

      const recommendations = within(canvas.getByRole('region', { name: 'Recommandations' }))
      const mickeyCard = recommendations.getByRole('link', { name: /Mickey 17/ })
      await expect(mickeyCard).toHaveAttribute('href', '/movie/696506')
      await expect(within(mickeyCard).getByRole('img', { name: 'Demandé' })).toBeVisible()
      await expect(within(recommendations.getByRole('link', { name: /Dune/ })).getByRole('img', { name: 'Disponible' })).toBeVisible()
      await expect(recommendations.getAllByRole('link')).toHaveLength(2)
      await expect(canvas.getByRole('region', { name: 'Titres similaires' })).toBeVisible()
      await expect(library.getMovie).not.toHaveBeenCalled()
    }

  const inFrench = (library: Library, requests: Requests) => () => {
    reset(library, requests)()
    void setLocale('fr', { reload: false })
    return () => {
      void setLocale('en', { reload: false })
    }
  }
</script>

{#snippet libraryTitle(library: Library, requests: Requests, surface: Surface, kind: LibraryMediaKind, tmdb: number)}
  <TitlePage
    admin={requests.admin}
    {kind}
    library={library.client}
    profiles={library.profiles}
    requests={requests.requests}
    settings={requests.settings}
    {surface}
    {tmdb}
  />
  <Toaster />
{/snippet}

<Story name="Series in the library, private" asChild globals={desktop} beforeEach={reset(published, publishedRequests)}>
  {@render libraryTitle(published, publishedRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story name="Series outside the library, private" asChild globals={desktop} beforeEach={reset(outside, outsideRequests)}>
  {@render libraryTitle(outside, outsideRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story name="Series outside the library on a phone" asChild globals={phone} beforeEach={reset(outside, outsideRequests)}>
  {@render libraryTitle(outside, outsideRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story name="Movie in French" asChild globals={desktop} beforeEach={inFrench(french, frenchRequests)}>
  {@render libraryTitle(french, frenchRequests, Surface.PUBLIC, LibraryMediaKind.MOVIE, 693_134)}
</Story>

<Story
  name="Library series, private surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(published, publishedRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Severance' })).toBeVisible()
    await expect(await canvas.findByRole('button', { name: 'Refresh metadata' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Delete' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Request more' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Remove Season 1' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Interactive search for Season 2' })).toBeVisible()
    await expect(canvas.getByRole('region', { name: 'Settings' })).toBeVisible()
    await expect(received(publishedRequests.getPlacement)).toMatchObject([{ kind: LibraryMediaKind.SERIES, tmdbId: 95_396 }])
    await expect(received(published.getSeries)).toMatchObject([{ id: 1 }])
    // The page opened by address, and Request more does not leave it.
    await expect(canvas.getByRole('link', { name: 'Series' })).toHaveAttribute('href', '/series')
    await expect(goto).not.toHaveBeenCalled()
  }}
>
  {@render libraryTitle(published, publishedRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="Library series, public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(published, publishedRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Severance' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Request more' })).toBeVisible()

    // Each selected season shows its availability, and the page offers nothing of the library.
    const seasons = within(canvas.getByRole('region', { name: 'Seasons' }))
    await expect(seasonNames(seasons)).toEqual(['Season 1', 'Season 2', 'Season 3'])
    await expect(within(seasons.getByText('Season 1').closest('.season') as HTMLElement).getByText('Available')).toBeVisible()
    await expect(within(seasons.getByText('Season 2').closest('.season') as HTMLElement).getByText('Partial')).toBeVisible()
    await expect(within(seasons.getByText('Season 3').closest('.season') as HTMLElement).getByText('Not wanted')).toBeVisible()
    await noLibraryActions(canvas)

    await expect(published.getSeries).not.toHaveBeenCalled()
    await expect(published.getMovie).not.toHaveBeenCalled()
    await expect(publishedRequests.getPlacement).not.toHaveBeenCalled()
    await expect(canvas.getByRole('link', { name: 'Discover' })).toHaveAttribute('href', '/discover')
  }}
>
  {@render libraryTitle(published, publishedRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="Series outside the library, private surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(outside, outsideRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'The Last of Us' })).toBeVisible()
    // The header says a request waits, and so does season 2.
    await expect(await canvas.findAllByText('Requested', { selector: '.status .label' })).toHaveLength(2)
    // The only action is Request more.
    await expect(canvas.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Request more'])
    await noLibraryActions(canvas)

    // The page lists TVDB's seasons, not TMDB's.
    const seasons = within(canvas.getByRole('region', { name: 'Seasons' }))
    await expect(seasonNames(seasons)).toEqual(['Season 1', 'Season 2'])
    await expect(seasons.getByText('9 episodes')).toBeVisible()
    const second = within(seasons.getByText('Season 2').closest('.season') as HTMLElement)
    await expect(second.getByText('Requested')).toBeVisible()
    await expect(second.getByText('7 episodes · next Jan 15, 2027')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Request more' }))
    const dialog = await dialogOf(canvas, 'Request more of The Last of Us')
    await expect(dialog.getByRole('checkbox', { name: /Season 2/ })).toBeChecked()
    await expect(dialog.getByRole('checkbox', { name: /Season 2/ })).toBeDisabled()
    await expect(dialog.getByRole('checkbox', { name: /Season 1/ })).not.toBeChecked()
    await expect(dialog.getByRole('checkbox', { name: /Season 1/ })).toBeEnabled()
    await expect(dialog.getByRole('button', { name: 'Request' })).toBeDisabled()

    // The picker starts with the add defaults.
    await expect(dialog.getByLabelText('Root folder')).toHaveDisplayValue('/mnt/usb/series')
    await waitFor(() => expect(dialog.getByLabelText('Quality profile')).toHaveDisplayValue('UHD - 2160p'))
    await expect(dialog.queryByRole('option', { name: '/mnt/media/library/movies' })).toBeNull()
    await expect(received(outsideRequests.getPlacement)).toMatchObject([{ kind: LibraryMediaKind.SERIES, tmdbId: 100_088 }])
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Series outside the library, public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(outside, outsideRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'The Last of Us' })).toBeVisible()
    await expect(canvas.getAllByRole('button').map((button) => button.textContent?.trim())).toEqual(['Request more'])
    await noLibraryActions(canvas)
    const seasons = within(canvas.getByRole('region', { name: 'Seasons' }))
    await expect(seasonNames(seasons)).toEqual(['Season 1', 'Season 2'])
    await expect(within(seasons.getByText('Season 2').closest('.season') as HTMLElement).getByText('Requested')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Request more' }))
    const dialog = await dialogOf(canvas, 'Request more of The Last of Us')
    await expect(dialog.getByRole('checkbox', { name: /Season 2/ })).toBeChecked()
    await expect(dialog.getByRole('checkbox', { name: /Season 2/ })).toBeDisabled()
    // The public picker names neither a folder nor a profile, and the page never asks for them.
    await expect(dialog.queryByLabelText('Root folder')).toBeNull()
    await expect(dialog.queryByLabelText('Quality profile')).toBeNull()
    await expect(outsideRequests.getPlacement).not.toHaveBeenCalled()
    await expect(outsideRequests.listRootFolders).not.toHaveBeenCalled()
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Approved request adds the title in place"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(approving, approvingRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request more' }))
    const dialog = await dialogOf(canvas, 'Request more of The Last of Us')
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 1/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))

    await waitFor(() => expect(approvingRequests.createApprovedRequest).toHaveBeenCalledTimes(1))
    await expect(received(approvingRequests.createApprovedRequest)).toMatchObject([
      { kind: LibraryMediaKind.SERIES, qualityProfileId: 2, rootFolderId: 4, seasons: [1], tmdbId: 100_088 },
    ])
    await expect(approvingRequests.createRequest).not.toHaveBeenCalled()

    // The page reads the title and its placement again, and shows the library block at the same address.
    await expect(await canvas.findByRole('button', { name: 'Refresh metadata' })).toBeVisible()
    await expect(await canvas.findByRole('button', { name: 'Remove Season 1' })).toBeVisible()
    await expect(canvas.getByRole('region', { name: 'Settings' })).toBeVisible()
    await expect(approvingRequests.getTitle).toHaveBeenCalledTimes(2)
    await expect(approvingRequests.getPlacement).toHaveBeenCalledTimes(2)
    await expect(goto).not.toHaveBeenCalled()
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(await canvas.findAllByText('Requested Season 1. The request is approved.')).not.toHaveLength(0)
    await waitFor(() => expect(canvas.getByRole('heading', { name: 'The Last of Us' })).toHaveFocus())
  }}
>
  {@render libraryTitle(approving, approvingRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Approval with a failed title refresh can be retried without another request"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    failedRefresh = false
    reset(staleLibrary, staleRequests)()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request' }))
    const dialog = await dialogOf(canvas, 'Request Mickey 17')
    await userEvent.click(dialog.getByRole('button', { name: 'Request' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(canvas.getByRole('button', { name: 'Request' })).toBeDisabled()
    await expect(canvas.getByRole('heading', { name: 'Mickey 17' })).toBeVisible()
    await expect(canvas.getByText('Something went wrong. TMDB is not answering')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('button', { name: 'Refresh metadata' })).toBeVisible()
    await expect(canvas.queryByRole('button', { name: 'Request' })).toBeNull()
    await expect(canvas.queryByRole('button', { name: 'Try again' })).toBeNull()
    await expect(staleRequests.createApprovedRequest).toHaveBeenCalledTimes(1)
    await expect(staleRequests.getPlacement).toHaveBeenCalledTimes(3)
  }}
>
  {@render libraryTitle(staleLibrary, staleRequests, Surface.PRIVATE, LibraryMediaKind.MOVIE, 696_506)}
</Story>

<Story
  name="Dismissing the picker does not unlock an in-flight request"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    pendingRequest = Promise.withResolvers()
    reset(outside, slowRequests)()
    return () => pendingRequest.resolve()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request' }))
    const dialog = await dialogOf(canvas, 'Request The Last of Us')
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 1/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))
    await waitFor(() => expect(slowRequests.createRequest).toHaveBeenCalledTimes(1))
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await userEvent.click(canvas.getByRole('button', { name: 'Request' }))
    await expect(canvas.queryByRole('dialog')).toBeNull()
    pendingRequest.resolve()
    await userEvent.click(await canvas.findByRole('button', { name: 'Request more' }))
    const next = await dialogOf(canvas, 'Request more of The Last of Us')
    await expect(next.getByRole('checkbox', { name: /Season 1/ })).toBeDisabled()
    await userEvent.click(next.getByRole('checkbox', { name: /Season 2/ }))
    await userEvent.click(next.getByRole('button', { name: 'Request 1 season' }))
    await waitFor(() => expect(received(slowRequests.createRequest)).toMatchObject([{ seasons: [1] }, { seasons: [2] }]))
  }}
>
  {@render libraryTitle(outside, slowRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="A request finishing after the picker was dismissed leaves focus where it is"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    pendingRequest = Promise.withResolvers()
    reset(outside, slowRequests)()
    return () => pendingRequest.resolve()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request' }))
    const dialog = await dialogOf(canvas, 'Request The Last of Us')
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 1/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))
    await waitFor(() => expect(slowRequests.createRequest).toHaveBeenCalledTimes(1))
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    const [elsewhere] = canvas.getAllByRole('link')
    elsewhere?.focus()
    await expect(elsewhere).toHaveFocus()
    pendingRequest.resolve()
    await canvas.findByRole('button', { name: 'Request more' })
    await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    await expect(elsewhere).toHaveFocus()
  }}
>
  {@render libraryTitle(outside, slowRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="A season locked while the picker is open does not count or get submitted"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    pendingEligibility = Promise.withResolvers()
    reset(changing, changingRequests)()
    return () => pendingEligibility.resolve()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Refresh metadata' }))
    const request = canvas.getByRole('button', { name: 'Request' })
    await userEvent.click(request)
    const dialog = await dialogOf(canvas, 'Request The Last of Us')
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 1/ }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 2/ }))
    await expect(dialog.getByRole('button', { name: 'Request 2 seasons' })).toBeEnabled()
    const first = changingRequests.titles[0]?.seasons[0]
    if (first !== undefined) {
      first.state = SELECTED
    }
    pendingEligibility.resolve()
    await waitFor(() => expect(dialog.getByRole('checkbox', { name: /Season 1/ })).toBeDisabled())
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))
    await waitFor(() => expect(received(changingRequests.createApprovedRequest)).toMatchObject([{ seasons: [2] }]))
    await waitFor(() => expect(request).toHaveFocus())
  }}
>
  {@render libraryTitle(changing, changingRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="Request more on a library series"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(more, moreRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request more' }))
    const dialog = await dialogOf(canvas, 'Request more of Severance')

    // The title keeps its own folder and profile, so the picker offers none. A season without an episode has no air date.
    await expect(dialog.queryByLabelText('Root folder')).toBeNull()
    await expect(dialog.getByRole('checkbox', { name: /Season 1/ })).toBeDisabled()
    await expect(dialog.getByRole('checkbox', { name: /Season 1/ })).toBeChecked()
    await expect(dialog.getByRole('checkbox', { name: /Season 3/ })).toHaveAccessibleName(/No episodes announced yet/)
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 3/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))

    await waitFor(() => expect(moreRequests.createApprovedRequest).toHaveBeenCalledTimes(1))
    await expect(received(moreRequests.createApprovedRequest)).toMatchObject([
      { kind: LibraryMediaKind.SERIES, qualityProfileId: 0, rootFolderId: 0, seasons: [3], tmdbId: 95_396 },
    ])
    // The library block reads the series again, and every season is wanted now.
    await expect(await canvas.findByRole('button', { name: 'Remove Season 3' })).toBeVisible()
    await waitFor(() => expect(canvas.queryByRole('button', { name: /^Request/ })).toBeNull())
  }}
>
  {@render libraryTitle(more, moreRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="Public request of a season"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(asking, askingRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request more' }))
    const dialog = await dialogOf(canvas, 'Request more of The Last of Us')
    await userEvent.click(dialog.getByRole('checkbox', { name: /Season 1/ }))
    await userEvent.click(dialog.getByRole('button', { name: 'Request 1 season' }))

    await waitFor(() => expect(askingRequests.createRequest).toHaveBeenCalledTimes(1))
    await expect(received(askingRequests.createRequest)).toMatchObject([{ kind: LibraryMediaKind.SERIES, seasons: [1], tmdbId: 100_088 }])
    await expect(askingRequests.createApprovedRequest).not.toHaveBeenCalled()
    await expect(askingRequests.getPlacement).not.toHaveBeenCalled()

    // Every season is requested now, so the page offers nothing more.
    const seasons = within(canvas.getByRole('region', { name: 'Seasons' }))
    await waitFor(() => expect(within(seasons.getByText('Season 1').closest('.season') as HTMLElement).getByText('Requested')).toBeVisible())
    await expect(canvas.queryByRole('button', { name: /^Request/ })).toBeNull()
    await expect(await canvas.findAllByText('Requested Season 1.')).not.toHaveLength(0)
  }}
>
  {@render libraryTitle(asking, askingRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Public request of a movie"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(movies, moviesRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Request' }))
    const dialog = await dialogOf(canvas, 'Request Mickey 17')
    await expect(dialog.queryByRole('group', { name: 'Seasons' })).toBeNull()
    await userEvent.click(dialog.getByRole('button', { name: 'Request' }))

    await waitFor(() => expect(moviesRequests.createRequest).toHaveBeenCalledTimes(1))
    await expect(received(moviesRequests.createRequest)).toMatchObject([{ kind: LibraryMediaKind.MOVIE, seasons: [], tmdbId: 696_506 }])
    // The movie waits for its request, so its button says so and is disabled.
    await waitFor(() => expect(canvas.getByRole('button', { name: 'Requested' })).toBeDisabled())
    await expect(canvas.queryByRole('button', { name: 'Request' })).toBeNull()
  }}
>
  {@render libraryTitle(movies, moviesRequests, Surface.PUBLIC, LibraryMediaKind.MOVIE, 696_506)}
</Story>

<Story
  name="French title, private surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={inFrench(french, frenchRequests)}
  play={frenchPlay(frenchRequests, french)}
>
  {@render libraryTitle(french, frenchRequests, Surface.PRIVATE, LibraryMediaKind.MOVIE, 693_134)}
</Story>

<Story
  name="French title, public surface"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={inFrench(french, frenchRequests)}
  play={frenchPlay(frenchRequests, french)}
>
  {@render libraryTitle(french, frenchRequests, Surface.PUBLIC, LibraryMediaKind.MOVIE, 693_134)}
</Story>

<Story
  name="Title unreadable"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    readings = 0
    reset(failing, failingRequests)()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByText('The title could not be read.')).toBeVisible()
    await expect(canvas.getByText('Something went wrong. TMDB is not answering')).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Mickey 17' })).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByRole('heading', { name: 'Mickey 17' })).toBeVisible()
    await expect(failingRequests.getTitle).toHaveBeenCalledTimes(2)
  }}
>
  {@render libraryTitle(failing, failingRequests, Surface.PUBLIC, LibraryMediaKind.MOVIE, 696_506)}
</Story>

<Story
  name="Title unknown to TMDB"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(unknown, unknownRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Title not found' })).toBeVisible()
    await expect(canvas.getByText('TMDB has no series with this ID.')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Discover' })).toHaveAttribute('href', '/discover')
  }}
>
  {@render libraryTitle(unknown, unknownRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 7)}
</Story>

<Story
  name="Back to search results"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reset(outside, outsideRequests)()
    return browserOpener('/discover/search?q=last', '/tv/100088', { search: { depth: 1 } })
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Back to results' }))
    await waitFor(() => expect(page.url.search).toBe('?q=last'))
    await expect(page.state.search).toEqual({ depth: 1 })
    await expect(goto).not.toHaveBeenCalled()
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Back to credits"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reset(outside, outsideRequests)()
    return browserOpener('/discover/search?q=pedro&person=7', '/tv/100088', { search: { depth: 2, fromResults: true } })
  }}
  play={async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Back to credits' }))
    await waitFor(() => expect(page.url.search).toBe('?q=pedro&person=7'))
    await expect(page.state.search).toEqual({ depth: 2, fromResults: true })
    await expect(goto).not.toHaveBeenCalled()
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Back to results uses the opener URL if its entry was replaced opening the title"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    reset(outside, outsideRequests)()
    return browserOpener('/discover/search?q=last', '/tv/100088', { search: { depth: 1 } }, true)
  }}
  play={async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole('button', { name: 'Back to results' }))
    await expect(goto).toHaveBeenCalledWith('/discover/search?q=last')
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PUBLIC, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Back to the series grid"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reset(outside, outsideRequests)()
    return browserOpener('/series', '/tv/100088')
  }}
  play={async ({ canvasElement }) => {
    const back = await within(canvasElement).findByRole('link', { name: 'Series' })
    await userEvent.click(back)
    await waitFor(() => expect(location.pathname).toBe('/series'))
  }}
>
  {@render libraryTitle(outside, outsideRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 100_088)}
</Story>

<Story
  name="Browser Back and Forward keep the movie title's original opener"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    reset(movies, moviesRequests)()
    return browserOpener('/movies')
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Movies' })).toBeVisible()
    await goto('/discover')
    await waitFor(() => expect(canvas.queryByRole('heading')).toBeNull())
    history.back()
    const back = await canvas.findByRole('link', { name: 'Movies' })
    await userEvent.click(back)
    await waitFor(() => expect(location.pathname).toBe('/movies'))
    history.forward()
    await expect(await canvas.findByRole('link', { name: 'Movies' })).toBeVisible()
  }}
>
  {#if page.url.pathname === titlePath}
    {@render libraryTitle(movies, moviesRequests, Surface.PUBLIC, LibraryMediaKind.MOVIE, 696_506)}
  {/if}
</Story>

<Story
  name="Back to Discover"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    reset(published, publishedRequests)()
    return browserOpener('/discover', '/tv/95396')
  }}
  play={async ({ canvasElement }) => {
    // Opened from Discover, a library title still goes back to Discover and not to its grid.
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Discover' })).toHaveAttribute('href', '/discover')
    await expect(canvas.queryByRole('link', { name: 'Series' })).toBeNull()
    await canvas.findByRole('button', { name: 'Refresh metadata' })
  }}
>
  {@render libraryTitle(published, publishedRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="A movie deleted elsewhere loses its library actions and reloads placement"
  asChild
  tags={['!dev']}
  beforeEach={reset(disappearingMovie, disappearingMovieRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Delete' }))
    const dialog = await dialogOf(canvas, 'Delete Mickey 17?')
    disappearingMovie.movies.splice(0)
    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await waitFor(() => expect(disappearingMovieRequests.getPlacement).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(canvas.getByRole('button', { name: 'Request' })).toBeEnabled())
    await noLibraryActions(canvas)
  }}
>
  {@render libraryTitle(disappearingMovie, disappearingMovieRequests, Surface.PRIVATE, LibraryMediaKind.MOVIE, 696_506)}
</Story>

<Story
  name="A series deleted elsewhere loses its library actions and reloads placement"
  asChild
  tags={['!dev']}
  beforeEach={reset(disappearingSeries, disappearingSeriesRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Delete' }))
    const dialog = await dialogOf(canvas, 'Delete Severance?')
    disappearingSeries.series.splice(0)
    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await waitFor(() => expect(disappearingSeriesRequests.getPlacement).toHaveBeenCalledTimes(2))
    await expect(await canvas.findByRole('link', { name: 'Discover' })).toBeVisible()
    await noLibraryActions(canvas)
  }}
>
  {@render libraryTitle(disappearingSeries, disappearingSeriesRequests, Surface.PRIVATE, LibraryMediaKind.SERIES, 95_396)}
</Story>

<Story
  name="Library address of a movie"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(redirecting, publishedRequests)}
  play={async () => {
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/movie/693134', { replaceState: true }))
  }}
>
  <TitleRedirect client={redirecting.client} id={1} kind={LibraryMediaKind.MOVIE} />
</Story>

<Story
  name="Library address of a series"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(redirecting, publishedRequests)}
  play={async () => {
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/tv/95396', { replaceState: true }))
  }}
>
  <TitleRedirect client={redirecting.client} id={1} kind={LibraryMediaKind.SERIES} />
</Story>

<Story
  name="A library lookup cannot redirect after leaving the old title address"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    pendingRedirect = Promise.withResolvers()
    redirectRead = Promise.withResolvers()
    reset(redirecting, publishedRequests)()
    page.url = new URL('/movies/1', location.origin)
  }}
  play={async () => {
    await redirectRead.promise
    page.url = new URL('/discover', location.origin)
    await tick()
    pendingRedirect.resolve()
    await waitFor(() => expect(redirecting.getMovie.mock.settledResults[0]?.type).toBe('fulfilled'))
    await new Promise(requestAnimationFrame)
    await expect(goto).not.toHaveBeenCalled()
  }}
>
  {#if page.url.pathname === '/movies/1'}
    <TitleRedirect client={delayedLibrary} id={1} kind={LibraryMediaKind.MOVIE} />
  {/if}
</Story>

<Story
  name="Two crew members with the same name render separately"
  asChild
  tags={['!dev']}
  beforeEach={reset(outside, duplicateCrew)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findAllByText('Alex Martin')).toHaveLength(2)
    await expect(canvas.getByText('Director')).toBeVisible()
    await expect(canvas.getByText('Writer')).toBeVisible()
  }}
>
  {@render libraryTitle(outside, duplicateCrew, Surface.PUBLIC, LibraryMediaKind.MOVIE, 696_506)}
</Story>

<Story
  name="Library address of a deleted title"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={reset(redirecting, publishedRequests)}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Not in the library' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Movies' })).toHaveAttribute('href', '/movies')
    await expect(goto).not.toHaveBeenCalled()
  }}
>
  <TitleRedirect client={redirecting.client} id={99} kind={LibraryMediaKind.MOVIE} />
</Story>
