<script module lang="ts">
  import { goto } from '$app/navigation'
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { dayFromNow, stubLibrary } from '@storybook-helpers/library-stub'
  import type { MovieInit, SeriesInit } from '@storybook-helpers/library-stub'
  import { stubRequests } from '@storybook-helpers/requests-stub'
  import { desktop, phone } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, mocked, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import TitlePage from '@/features/requests/title-page.svelte'
  import { ErrorDetailSchema } from '@/gen/armadarr/v1/errors_pb'
  import { IssueSchema } from '@/gen/armadarr/v1/issues_pb'
  import {
    LibraryAvailability,
    LibraryMediaKind,
    LibrarySubtitleFileSchema,
    MinimumAvailability,
    SeriesStatus,
    SeriesType,
  } from '@/gen/armadarr/v1/library_pb'
  import { Surface } from '@/gen/armadarr/v1/session_pb'
  import { SubtitlesService } from '@/gen/armadarr/v1/subtitles_pb'
  import type { SearchSubtitlesRequest } from '@/gen/armadarr/v1/subtitles_pb'
  import { setLocale } from '@/lib/paraglide/runtime'

  import Series from './series.svelte'

  const { Story } = defineMeta({ component: TitlePage, parameters: { layout: 'fullscreen' }, title: 'Features/Library/Title' })

  const dunePath = '/mnt/media/library/movies/Dune Part Two (2024) {tmdb-693134}'
  const duneName = 'Dune Part Two (2024) {tmdb-693134}'
  const duneSummary = { id: 1, missing: false, posterPath: '', title: 'Dune: Part Two', year: 2024 }

  const duneFile = {
    edition: 'IMAX',
    formatScore: 3250n,
    id: 1,
    matchedFormats: [
      { name: 'Remux', value: 1250 },
      { name: 'Dolby Vision', value: 2000 },
    ],
    mediaInfo: {
      container: 'matroska,webm',
      tracks: [
        {
          bitDepth: 10,
          codec: 'hevc',
          colorTransfer: 'smpte2084',
          dolbyVisionProfile: 8,
          hdr10Plus: true,
          height: 2160,
          index: 0,
          kind: 'video',
          width: 3840,
        },
        {
          channelLayout: '7.1',
          channels: 8,
          codec: 'truehd',
          default: true,
          index: 1,
          kind: 'audio',
          language: 'eng',
          profile: 'Dolby TrueHD + Dolby Atmos',
        },
        { channelLayout: '5.1', channels: 6, codec: 'ac3', index: 2, kind: 'audio', language: 'fra' },
        { codec: 'subrip', forced: true, index: 3, kind: 'subtitle', language: 'eng' },
        { codec: 'hdmv_pgs_subtitle', hearingImpaired: true, index: 4, kind: 'subtitle', language: 'jpn' },
      ],
    },
    path: `${dunePath}/${duneName}.mkv`,
    quality: 'Bluray-2160p',
    qualityRevision: 1,
    releaseGroup: 'FraMeSToR',
    sizeBytes: 31_200_000_000n,
    subtitleFiles: [
      { forced: true, language: 'fr', origin: 'external', path: `${dunePath}/${duneName}.fr.forced.srt` },
      { hearingImpaired: true, language: 'en', origin: 'provider', path: `${dunePath}/${duneName}.en.sdh.srt` },
    ],
  }

  const probeFailed = {
    firstSeenAt: { seconds: 1_781_524_800n },
    id: 7,
    params: { error: 'ffprobe failed: Invalid data found when processing input.' },
    reason: 'probe_failed',
    scope: '1/titles',
    source: 'library.scan',
    subject: duneFile.path,
  }

  const dune: MovieInit = {
    file: duneFile,
    issues: [probeFailed],
    minimumAvailability: MinimumAvailability.RELEASED,
    originalLanguage: 'en',
    overview: 'Paul Atreides unites with the Fremen while seeking revenge against the conspirators who destroyed his family.',
    path: dunePath,
    qualityProfileId: 2,
    runtimeMinutes: 167,
    summary: duneSummary,
    tmdbId: 693_134,
    tmdbOriginalLanguage: 'en',
    tmdbRating: { score: 8.152, votes: 7311 },
  }
  const mickey: MovieInit = {
    minimumAvailability: MinimumAvailability.RELEASED,
    path: '/mnt/media/library/movies/Mickey 17 (2025) {tmdb-696506}',
    qualityProfileId: 1,
    summary: { id: 2, missing: true, posterPath: '', title: 'Mickey 17', year: 2025 },
    tmdbId: 696_506,
  }

  const severancePath = '/mnt/media/library/series/Severance (2022) {tvdb-371980}'
  const severanceFile = (
    id: number,
    season: number,
    episode: number,
    subtitleFiles: NonNullable<SeriesInit['files']>[number]['subtitleFiles'] = []
  ) => {
    const name = `Severance (2022) - S0${season}E0${episode}`
    return {
      id,
      mediaInfo: {
        container: 'matroska,webm',
        tracks: [
          { bitDepth: 8, codec: 'h264', height: 1080, index: 0, kind: 'video', width: 1920 },
          { channelLayout: '5.1', channels: 6, codec: 'eac3', index: 1, kind: 'audio', language: 'eng' },
        ],
      },
      path: `${severancePath}/Season 0${season}/${name}.mkv`,
      quality: 'WEBDL-1080p',
      qualityRevision: 1,
      releaseGroup: 'NTb',
      sizeBytes: 3_400_000_000n,
      subtitleFiles,
    }
  }
  const episode = (number: number, title: string, airedDays: number | undefined, fileId = 0, missing = false) => ({
    airedAt: airedDays === undefined ? undefined : dayFromNow(airedDays),
    fileId,
    missing,
    number,
    title,
  })

  const sidecarPath = `${severancePath}/Season 02/Severance (2022) - S02E01.de.srt`
  const severance: SeriesInit = {
    files: [
      severanceFile(11, 1, 1, [{ language: 'de', origin: 'external', path: `${severancePath}/Season 01/Severance (2022) - S01E01.de.srt` }]),
      severanceFile(12, 1, 2),
      severanceFile(13, 1, 3),
      severanceFile(21, 2, 1),
    ],
    originalLanguage: 'en',
    overview: 'Mark leads a team of office workers whose memories have been surgically divided between their work and personal lives.',
    path: severancePath,
    qualityProfileId: 1,
    runtimeMinutes: 50,
    seasons: [
      { availability: LibraryAvailability.UNSPECIFIED, episodes: [episode(1, 'A Special Look', -500)], number: 0, selected: false },
      {
        availability: LibraryAvailability.AVAILABLE,
        episodes: [episode(1, 'Good News About Hell', -400, 11), episode(2, 'Half Loop', -390, 12), episode(3, 'In Perpetuity', -380, 13)],
        number: 1,
        selected: true,
      },
      {
        availability: LibraryAvailability.PARTIAL,
        episodes: [episode(1, 'Hello, Ms. Cobel', -30, 21), episode(2, 'Goodbye, Mrs. Selvig', -20, 0, true), episode(3, 'Who Is Alive?', 20)],
        number: 2,
        selected: true,
      },
      { availability: LibraryAvailability.UNSPECIFIED, episodes: [], number: 3, selected: false },
    ],
    seriesType: SeriesType.STANDARD,
    summary: {
      availability: LibraryAvailability.PARTIAL,
      id: 1,
      posterPath: '',
      status: SeriesStatus.CONTINUING,
      title: 'Severance',
      year: 2022,
    },
    tmdbId: 95_396,
    tmdbOriginalLanguage: 'en',
    tmdbRating: { score: 8.4, votes: 2174 },
    tvdbId: 371_980,
  }

  const localized: SeriesInit = {
    ...severance,
    files: [],
    seasons: [
      {
        availability: LibraryAvailability.PARTIAL,
        episodes: [{ airedAt: { seconds: 1_709_251_200n }, fileId: 0, missing: false, number: 1, title: 'Pilot' }],
        number: 1,
        selected: true,
      },
    ],
    tmdbRating: { score: 8.4, votes: 1234 },
  }

  const removalFailure = {
    firstSeenAt: { seconds: 1_781_524_800n },
    id: 9,
    params: { error: 'permission denied' },
    reason: 'season_delete_failed',
    scope: 'series/1',
    source: 'library.remove_season',
    subject: sidecarPath,
  }

  const seasonPaths = [`${severancePath}/Season 02/Severance (2022) - S02E01.mkv`, sidecarPath]

  const duneStub = stubLibrary({ movies: [dune, mickey] })
  const editing = stubLibrary({ movies: [dune] })
  const relabeling = stubLibrary({ movies: [dune] })
  const refreshing = stubLibrary({ movies: [dune] })
  const deleting = stubLibrary({ movies: [dune] })
  const moved = stubLibrary({ movies: [dune] })
  const missing = stubLibrary({ movies: [dune, mickey] })

  const seasons = stubLibrary({ series: [severance] })
  const localizedStub = stubLibrary({ series: [localized] })
  const episodes = stubLibrary({ series: [severance] })
  const targeted = stubLibrary({
    series: [
      {
        ...severance,
        files: [
          { ...severanceFile(81, 1, 1), missingSubtitles: [{ language: 'en' }] },
          { ...severanceFile(82, 1, 2), missingSubtitles: [{ language: 'en' }], path: '/series/video.mkv' },
        ],
        seasons: [{ episodes: [episode(1, 'First', -2, 81), episode(2, 'Second', -1, 82)], number: 2 }],
        summary: { ...severance.summary, id: 7 },
        tmdbId: 600,
      },
    ],
  })
  const searchEpisodeSubtitles = fn(({ mediaFileId }: SearchSubtitlesRequest) => {
    const file = targeted.series[0]?.files.find((candidate) => candidate.id === mediaFileId)
    if (!file) {
      throw new ConnectError('No episode file', Code.NotFound)
    }
    file.subtitleFiles = [create(LibrarySubtitleFileSchema, { id: 45, language: 'en', origin: 'provider', verdict: 'passed' })]
    file.missingSubtitles = []
    return { subtitleFiles: file.subtitleFiles }
  })
  const episodeSubtitles = createClient(
    SubtitlesService,
    createRouterTransport(({ service }) => {
      service(SubtitlesService, { searchSubtitles: searchEpisodeSubtitles })
    })
  )
  const seriesEditing = stubLibrary({ series: [severance] })
  const seriesDeleting = stubLibrary({ series: [severance] })
  const refreshFailing = stubLibrary({
    overrides: {
      refreshTitle: () => {
        const [failed] = refreshFailing.series
        failed?.issues.push(
          create(IssueSchema, {
            id: 11,
            params: { incomingId: '9101', retainedId: '7104' },
            reason: 'episode_number_conflict',
            scope: 'series/1',
            source: 'library.refresh',
            subject: 'S01E04',
          })
        )
        throw new ConnectError('TVDB reuses S01E04 for another episode', Code.FailedPrecondition, undefined, [
          {
            desc: ErrorDetailSchema,
            value: { params: { episode: '4', incomingId: '42', retainedId: '41', season: '1' }, reason: 'episode_number_conflict' },
          },
        ])
      },
    },
    series: [severance],
  })
  const removal = stubLibrary({
    overrides: { previewRemoveSeason: () => ({ paths: seasonPaths, previewToken: 'first' }) },
    series: [severance],
  })
  let staleRemovals = 0
  let stalePreviews = 0
  const stale = stubLibrary({
    overrides: {
      previewRemoveSeason: () => {
        stalePreviews += 1
        return stalePreviews === 1
          ? { paths: [seasonPaths[0]], previewToken: 'first', sharedVideo: true }
          : { paths: seasonPaths, previewToken: 'second', sharedVideo: true }
      },
      removeSeason: () => {
        staleRemovals += 1
        if (staleRemovals === 1) {
          throw new ConnectError('the files changed since the preview', Code.FailedPrecondition)
        }
      },
    },
    series: [severance],
  })
  const partial = stubLibrary({
    overrides: {
      previewRemoveSeason: () => ({ paths: seasonPaths, previewToken: 'first' }),
      removeSeason: () => {
        // The season is deselected and the video deleted, but the sidecar stays.
        const season = partial.series[0]?.seasons.find((candidate) => candidate.number === 2)
        if (season !== undefined) {
          season.selected = false
        }
        partial.series[0]?.issues.push(create(IssueSchema, removalFailure))
        throw new ConnectError('could not remove every file or save the season removal; check the series and Issues', Code.Internal)
      },
    },
    series: [severance],
  })
  const unpreviewable = stubLibrary({
    overrides: {
      previewRemoveSeason: () => {
        throw new ConnectError('library root is unavailable', Code.Internal)
      },
    },
    series: [severance],
  })

  const requestStubs = new Map<ReturnType<typeof stubLibrary>, ReturnType<typeof stubRequests>>()
  /** The request services over the library a story holds, so the title page reads its titles from it. */
  const requestsOf = (library: ReturnType<typeof stubLibrary>) => {
    const known = requestStubs.get(library) ?? stubRequests({ library })
    requestStubs.set(library, known)
    return known
  }

  /** The requests a server handler received, oldest first. */
  const requests = (handler: { mock: { calls: readonly (readonly unknown[])[] } }) => handler.mock.calls.map(([request]) => request)

  /** The dialog fades in, so its content is read once it shows. */
  const dialogOf = async (canvas: ReturnType<typeof within>, name: string) => {
    const dialog = await canvas.findByRole('dialog', { name })
    await waitFor(() => expect(dialog).toBeVisible())
    return within(dialog)
  }

  const settingsOf = async (canvas: ReturnType<typeof within>) => {
    await userEvent.click(await canvas.findByRole('button', { name: 'Settings' }))
    return dialogOf(canvas, 'Settings')
  }

  const toastOf = async (canvas: ReturnType<typeof within>, text: string | RegExp) => {
    // A toast of an earlier story may still be on screen, so the newest one counts.
    const toasts = await canvas.findAllByText(text)
    await waitFor(() => expect(toasts.at(-1)).toBeVisible())
  }

  const seasonOf = (canvas: ReturnType<typeof within>, name: string) => {
    const heading = canvas.getByText(name, { selector: 'b' })
    const row = heading.closest('.season')
    if (!(row instanceof HTMLElement)) {
      throw new Error(`no row for ${name}`)
    }
    return within(row)
  }

  const rowOf = (scope: ReturnType<typeof within>, text: string) => {
    const row = scope.getByText(text).closest('li')
    if (row === null) {
      throw new Error(`no row for ${text}`)
    }
    return within(row)
  }
</script>

{#snippet titleView(stub: ReturnType<typeof stubLibrary>, kind: LibraryMediaKind, tmdb: number)}
  {@const requests = requestsOf(stub)}
  <TitlePage
    admin={requests.admin}
    {kind}
    library={stub.client}
    profiles={stub.profiles}
    requests={requests.requests}
    settings={requests.settings}
    surface={Surface.PRIVATE}
    {tmdb}
  />
  <Toaster />
{/snippet}

{#snippet movieView(stub: ReturnType<typeof stubLibrary>, id = 1)}
  {@render titleView(stub, LibraryMediaKind.MOVIE, stub.movies.find((movie) => movie.summary?.id === id)?.tmdbId ?? 0)}
{/snippet}

{#snippet seriesView(stub: ReturnType<typeof stubLibrary>)}
  {@render titleView(stub, LibraryMediaKind.SERIES, stub.series[0]?.tmdbId ?? 0)}
{/snippet}

<Story name="Movie" asChild globals={desktop} beforeEach={() => duneStub.reset()}>
  {@render movieView(duneStub)}
</Story>

<Story name="Movie on a phone" asChild globals={phone} beforeEach={() => duneStub.reset()}>
  {@render movieView(duneStub)}
</Story>

<Story name="Series" asChild globals={desktop} beforeEach={() => seasons.reset()}>
  {@render seriesView(seasons)}
</Story>

<Story name="Series on a phone" asChild globals={phone} beforeEach={() => seasons.reset()}>
  {@render seriesView(seasons)}
</Story>

<Story
  name="Dates, votes and language in English"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => localizedStub.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: /^Season 1/ }))
    await expect(canvas.getByText(/Mar 1, 2024/)).toBeVisible()
    await expect(canvas.getByText('(1,234 votes)')).toBeInTheDocument()
    await expect(canvas.getByText('Original language:').parentElement).toHaveTextContent(/English$/)
  }}
>
  {@render seriesView(localizedStub)}
</Story>

<Story
  name="Dates, votes and language in French"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    localizedStub.reset()
    void setLocale('fr', { reload: false })
    return () => {
      void setLocale('en', { reload: false })
    }
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: /^Saison 1/ }))
    await expect(canvas.getByText(/1 mars 2024/)).toBeVisible()
    await expect(canvas.getByText('(1\u202f234 votes)', { normalizer: (text) => text.trim() })).toBeInTheDocument()
    await expect(canvas.getByText(/^Langue d’origine\s:$/u).parentElement).toHaveTextContent(/anglais$/)
  }}
>
  {@render seriesView(localizedStub)}
</Story>

<Story
  name="Movie details"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => duneStub.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Dune: Part Two' })).toBeVisible()
    await expect(canvas.getByText('2024')).toBeVisible()
    await expect(canvas.getByText('167 min')).toBeVisible()
    await expect(canvas.getByText('English', { selector: '.fact' })).toHaveTextContent('Original language: English')
    await expect(canvas.getByText('Available', { selector: '.status .label' })).toBeVisible()
    await expect(await within(canvas.getByRole('region', { name: 'Details' })).findByText(dunePath)).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Movies' })).toHaveAttribute('href', '/movies')

    const media = within(canvas.getByRole('region', { name: 'Media' }))
    await expect(media.getByText(`${duneName}.mkv`)).toBeVisible()
    await expect(media.getByText('31 GB')).toBeVisible()
    await expect(media.getByText('Bluray-2160p')).toBeVisible()
    await expect(media.getByText('Score').nextElementSibling).toHaveTextContent('3250')
    await userEvent.hover(media.getByRole('button', { name: '3250' }))
    await expect(media.getByRole('tooltip')).toHaveTextContent(/^Dolby Vision \+2000\s*Remux \+1250$/)
    await expect(media.getByText('FraMeSToR')).toBeVisible()
    await expect(media.getByText('IMAX')).toBeVisible()
    await expect(media.getByText('matroska,webm')).toBeVisible()

    // Tracks from the stored snapshot.
    await expect(media.getByText('HEVC · 3840×2160 · 10-bit · Dolby Vision profile 8 · HDR10+')).toBeVisible()
    const atmos = rowOf(media, 'Dolby TrueHD + Dolby Atmos · 7.1 · English')
    await expect(atmos.getByText('Default')).toBeVisible()
    await expect(media.getByText('Dolby Digital · 5.1 · French')).toBeVisible()

    // Embedded tracks and sidecar files share one list, told apart by their tags.
    const subtitles = canvas.getAllByRole('listitem').filter((item) => item.closest('.subtitles') !== null)
    await expect(subtitles.map((item) => item.innerText.replaceAll(/\s+/g, ' ').trim())).toEqual([
      'English SubRip Forced Embedded',
      'English SubRip SDH External Downloaded',
      'French SubRip Forced External',
      'Japanese PGS SDH Embedded',
    ])
    // The card never names a sidecar.
    await expect(canvasElement.textContent).not.toContain('.srt')
    await expect(canvasElement.textContent).not.toContain(`${duneName}.fr`)

    // The issue is the shared display, linking to its row.
    await expect(canvas.getByText('Could not analyze the video: ffprobe failed: Invalid data found when processing input.')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#7')
    const settings = await settingsOf(canvas)
    await expect(settings.getByLabelText('Quality profile')).toHaveValue('2')
    await expect(settings.getByLabelText('Minimum availability')).toHaveDisplayValue('Released')
  }}
>
  {@render movieView(duneStub)}
</Story>

<Story
  name="Movie without a file"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => missing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Mickey 17' })).toBeVisible()
    await expect(canvas.getByText('Missing', { selector: '.status .label' })).toBeVisible()
    await expect(await canvas.findByRole('heading', { name: 'No file' })).toBeVisible()
    await expect(canvas.queryByText('Video and audio')).toBeNull()
  }}
>
  {@render movieView(missing, 2)}
</Story>

<Story
  name="Movie profile and availability"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => editing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const settings = await settingsOf(canvas)
    await expect(await settings.findByRole('option', { name: 'HD - 1080p' })).toBeInTheDocument()
    await userEvent.selectOptions(settings.getByLabelText('Quality profile'), 'Remux - 1080p')
    await waitFor(() => expect(requests(editing.updateMovie)).toHaveLength(1))
    await userEvent.selectOptions(settings.getByLabelText('Minimum availability'), 'In cinemas')
    await waitFor(() => expect(requests(editing.updateMovie)).toHaveLength(2))
    await expect(requests(editing.updateMovie)).toMatchObject([
      { id: 1, minimumAvailability: MinimumAvailability.RELEASED, qualityProfileId: 3 },
      { id: 1, minimumAvailability: MinimumAvailability.IN_CINEMAS, qualityProfileId: 3 },
    ])
    await expect(await canvas.findAllByText('Saved')).not.toHaveLength(0)
    // The saved values come back from the server.
    await waitFor(() => expect(editing.getMovie).toHaveBeenCalledTimes(3))
    await expect(settings.getByLabelText('Quality profile')).toHaveDisplayValue('Remux - 1080p')
  }}
>
  {@render movieView(editing)}
</Story>

<Story
  name="Movie original language"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => relabeling.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const language = (await settingsOf(canvas)).getByLabelText('Original language')
    await expect(language).toHaveDisplayValue('As on TMDB (English)')
    await userEvent.selectOptions(language, 'Spanish')
    await waitFor(() => expect(requests(relabeling.updateMovie)).toHaveLength(1))
    await expect(requests(relabeling.updateMovie)).toMatchObject([{ id: 1, originalLanguageOverride: 'es', qualityProfileId: 2 }])
    // The header shows the effective language the server returns.
    await waitFor(() => expect(canvas.getByText('Original language:').parentElement).toHaveTextContent('Original language: Spanish'))
    await userEvent.selectOptions(language, 'As on TMDB (English)')
    await waitFor(() => expect(requests(relabeling.updateMovie)).toHaveLength(2))
    await expect(requests(relabeling.updateMovie)[1]).toMatchObject({ originalLanguageOverride: '' })
  }}
>
  {@render movieView(relabeling)}
</Story>

<Story
  name="Refresh metadata"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => refreshing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Refresh metadata' }))
    await toastOf(canvas, 'Refreshed Dune: Part Two')
    await expect(requests(refreshing.refreshTitle)).toMatchObject([{ id: 1, mediaKind: LibraryMediaKind.MOVIE }])
    await waitFor(() => expect(refreshing.getMovie).toHaveBeenCalledTimes(2))
  }}
>
  {@render movieView(refreshing)}
</Story>

<Story
  name="Refresh conflict"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => refreshFailing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Refresh metadata' }))
    await toastOf(canvas, 'Not refreshed: TVDB episode 42 now uses season 1, episode 4, but episode 41 still has a file.')
    // The conflict is an issue of the title now, shown by the standard display after the reload.
    await expect(await canvas.findByText('S01E04: retained TVDB episode 7104 has a file; TVDB episode 9101 now uses its number.')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#11')
    await expect(canvas.getByRole('button', { name: 'Refresh metadata' })).toBeEnabled()
  }}
>
  {@render seriesView(refreshFailing)}
</Story>

<Story
  name="Delete movie"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    deleting.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Delete' }))
    const dialog = await dialogOf(canvas, 'Delete Dune: Part Two?')
    await expect(dialog.getByText(dunePath)).toBeVisible()
    await expect(dialog.getByText(/The folder and every file in it are deleted/)).toBeVisible()

    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/movies'))
    await expect(deleting.deleteTitle).toHaveBeenCalledTimes(1)
    await expect(requests(deleting.deleteTitle)).toMatchObject([{ confirmedPath: dunePath, id: 1, mediaKind: LibraryMediaKind.MOVIE }])
  }}
>
  {@render movieView(deleting)}
</Story>

<Story
  name="Delete after the folder moved"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    moved.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Delete' }))
    const dialog = await dialogOf(canvas, 'Delete Dune: Part Two?')
    await expect(dialog.getByText(dunePath)).toBeVisible()

    // A scan moved the folder after the dialog opened.
    const movedPath = '/mnt/media/library/movies/Dune Part Two (2024) {tmdb-693134} [4K]'
    const [title] = moved.movies
    if (title !== undefined) {
      title.path = movedPath
    }
    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('The folder changed. Check its path and confirm again.')
    await expect(goto).not.toHaveBeenCalled()

    // The dialog names the new folder, and only a new confirmation carries it.
    await expect(await dialog.findByText(movedPath)).toBeVisible()
    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/movies'))
    await expect(requests(moved.deleteTitle)).toMatchObject([
      { confirmedPath: dunePath, id: 1, mediaKind: LibraryMediaKind.MOVIE },
      { confirmedPath: movedPath, id: 1, mediaKind: LibraryMediaKind.MOVIE },
    ])
  }}
>
  {@render movieView(moved)}
</Story>

<Story
  name="Seasons"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => seasons.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Severance' })).toBeVisible()
    await expect(canvas.getByText('2022')).toBeVisible()
    await expect(canvas.getByText('Continuing', { selector: 'p span:not(.label)' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Series' })).toHaveAttribute('href', '/series')
    await canvas.findByRole('button', { name: /^Season 1/ })

    // Specials come last, and only wanted seasons show availability and Remove.
    await expect(canvas.getAllByText(/^(Season \d|Specials)$/).map((name) => name.textContent)).toEqual([
      'Season 1',
      'Season 2',
      'Season 3',
      'Specials',
    ])
    const first = seasonOf(canvas, 'Season 1')
    await expect(first.getByText('3 of 3 episodes')).toBeVisible()
    await expect(first.getByText('Available')).toBeVisible()
    await expect(first.getByRole('button', { name: 'Remove Season 1' })).toBeVisible()
    const second = seasonOf(canvas, 'Season 2')
    await expect(second.getByText(/^1 of 3 episodes · 1 missing · next /)).toBeVisible()
    await expect(second.getByText('Partial')).toBeVisible()
    await expect(second.getByRole('button', { name: 'Remove Season 2' })).toBeVisible()
    const third = seasonOf(canvas, 'Season 3')
    await expect(third.getByText('No episodes announced yet')).toBeVisible()
    await expect(third.getByText('Not wanted')).toBeVisible()
    await expect(third.queryByRole('button', { name: /Remove/ })).toBeNull()
    await expect(seasonOf(canvas, 'Specials').getByText('Not wanted')).toBeVisible()

    // An episode is Missing only when the server says so.
    await userEvent.click(second.getByRole('button', { name: /^Season 2/ }))
    await expect(second.getByText('Missing', { selector: '.state' })).toBeVisible()
    await expect(rowOf(second, 'Who Is Alive?').getByText(/^Airs /)).toBeVisible()
    await expect(rowOf(second, 'Hello, Ms. Cobel').getByText('WEBDL-1080p')).toBeVisible()
    await userEvent.click(seasonOf(canvas, 'Specials').getByRole('button', { name: /^Specials/ }))
    await expect(canvas.getByText('S00E01')).toBeVisible()
    await expect(canvas.getByText('No file')).toBeVisible()
  }}
>
  {@render seriesView(seasons)}
</Story>

<Story
  name="A file link expands only its current episode and focuses subtitles"
  asChild
  beforeEach={() => {
    targeted.reset()
    page.url = new URL('/tv/600?media=82', location.origin)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const media = within(await canvas.findByRole('region', { name: 'Media' }))
    await expect(media.getByText('video.mkv')).toBeVisible()
    await expect(canvas.getByRole('button', { name: /^S02E01/ })).toHaveAttribute('aria-expanded', 'false')
    await expect(canvas.getByRole('button', { name: /^S02E02/ })).toHaveAttribute('aria-expanded', 'true')
    await expect(document.activeElement).not.toBe(document.body)
    await expect(document.activeElement).toContainElement(media.getByRole('heading', { name: 'Subtitles' }))
  }}
>
  {@render seriesView(targeted)}
</Story>

<Story
  name="An episode subtitle search keeps the linked episode collapsed"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    searchEpisodeSubtitles.mockClear()
    targeted.reset()
    page.url = new URL('/tv/600?media=82', location.origin)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const linked = await canvas.findByRole('button', { name: /^S02E02/ })
    await expect(linked).toHaveAttribute('aria-expanded', 'true')
    await userEvent.click(linked)
    await expect(linked).toHaveAttribute('aria-expanded', 'false')

    await userEvent.click(canvas.getByRole('button', { name: /^S02E01/ }))
    const media = within(canvas.getByRole('region', { name: 'Media' }))
    await userEvent.click(media.getByRole('button', { name: 'Search for English subtitles' }))
    await expect(await media.findByText('Passed')).toBeVisible()
    await expect(requests(searchEpisodeSubtitles)).toMatchObject([{ mediaFileId: 81 }])
    await expect(linked).toHaveAttribute('aria-expanded', 'false')

    // A fresh navigation to the same link can open it again.
    page.url = new URL(page.url.href)
    await waitFor(() => expect(linked).toHaveAttribute('aria-expanded', 'true'))
  }}
>
  <Series client={targeted.client} id={7} ondeleted={() => {}} profiles={targeted.profiles} subtitles={episodeSubtitles}>
    {#snippet children(parts)}{@render parts.main()}{/snippet}
  </Series>
</Story>

<Story
  name="A shared legacy video cannot select one episode"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    targeted.reset()
    const season = targeted.series[0]?.seasons[0]
    const second = season?.episodes[1]
    if (!season || !second) {
      throw new Error('Missing second episode')
    }
    season.episodes.push({ ...second, number: 3, title: 'Third' })
    page.url = new URL('/tv/600?media=82', location.origin)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('button', { name: /^Season 2/ })).toHaveAttribute('aria-expanded', 'false')
    await expect(canvas.queryByRole('region', { name: 'Media' })).toBeNull()
  }}
>
  {@render seriesView(targeted)}
</Story>

<Story
  name="Episode files"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => episodes.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: /^Season 1/ }))
    await expect(canvas.queryByRole('region', { name: 'Media' })).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: /S01E01/ }))

    const card = canvas.getByRole('region', { name: 'Media' })
    const media = within(card)
    await expect(media.getByText('Severance (2022) - S01E01.mkv')).toBeVisible()
    await expect(media.getByText('Score').nextElementSibling).toHaveTextContent('Unscored')
    await userEvent.hover(media.getByRole('button', { name: 'Unscored' }))
    await expect(media.getByRole('tooltip')).toHaveTextContent('Some custom formats could not be evaluated.')
    await expect(media.getByText('H.264 · 1920×1080 · 8-bit')).toBeVisible()
    await expect(media.getByText('Dolby Digital Plus · 5.1 · English')).toBeVisible()
    const german = rowOf(media, 'German')
    await expect(german.getByText('SubRip')).toBeVisible()
    await expect(german.getByText('External')).toBeVisible()
    await expect(canvasElement.textContent).not.toContain('.de.srt')

    // It contrasts with the season panel around it.
    const panel = canvas.getByRole('region', { name: 'Seasons' })
    await expect(getComputedStyle(card).backgroundColor).not.toBe(getComputedStyle(panel).backgroundColor)

    // An episode without a file offers no card.
    await expect(canvas.queryByRole('button', { name: /S02E02/ })).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: /S01E01/ }))
    await expect(canvas.queryByRole('region', { name: 'Media' })).toBeNull()
  }}
>
  {@render seriesView(episodes)}
</Story>

<Story
  name="Series type and profile"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => seriesEditing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const settings = await settingsOf(canvas)
    await expect(await settings.findByRole('option', { name: 'HD - 1080p' })).toBeInTheDocument()
    await expect(settings.getByLabelText('Series type')).toHaveDisplayValue('Standard')
    await userEvent.selectOptions(settings.getByLabelText('Series type'), 'Anime')
    await waitFor(() => expect(requests(seriesEditing.updateSeries)).toHaveLength(1))
    await userEvent.selectOptions(settings.getByLabelText('Quality profile'), 'UHD - 2160p')
    await waitFor(() => expect(requests(seriesEditing.updateSeries)).toHaveLength(2))
    await expect(requests(seriesEditing.updateSeries)).toMatchObject([
      { id: 1, qualityProfileId: 1, seriesType: SeriesType.ANIME },
      { id: 1, qualityProfileId: 2, seriesType: SeriesType.ANIME },
    ])
  }}
>
  {@render seriesView(seriesEditing)}
</Story>

<Story
  name="Delete series"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    seriesDeleting.reset()
    mocked(goto).mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Delete' }))
    const dialog = await dialogOf(canvas, 'Delete Severance?')
    await expect(dialog.getByText(severancePath)).toBeVisible()
    await userEvent.click(dialog.getByRole('button', { name: 'Delete folder' }))
    await waitFor(() => expect(goto).toHaveBeenCalledWith('/series'))
    await expect(requests(seriesDeleting.deleteTitle)).toMatchObject([{ confirmedPath: severancePath, id: 1, mediaKind: LibraryMediaKind.SERIES }])
  }}
>
  {@render seriesView(seriesDeleting)}
</Story>

<Story
  name="Remove season"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => removal.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Season 2' }))
    const dialog = await dialogOf(canvas, 'Remove Season 2 from Severance?')
    await expect(requests(removal.previewRemoveSeason)).toMatchObject([{ seasonNumber: 2, seriesId: 1 }])
    await expect(dialog.getByText(/This deletes 2 files from disk and stops automatic grabs for this season\./)).toBeVisible()
    const files = within(dialog.getByRole('list', { name: 'Files to delete' }))
    await expect(files.getAllByRole('listitem').map((item) => item.textContent)).toEqual(seasonPaths)
    await expect(dialog.queryByText(/shared with another season/)).toBeNull()
    await expect(removal.removeSeason).not.toHaveBeenCalled()

    await userEvent.click(dialog.getByRole('button', { name: 'Remove season' }))
    await toastOf(canvas, 'Removed Season 2 from Severance')
    await expect(requests(removal.removeSeason)).toMatchObject([{ previewToken: 'first', seasonNumber: 2, seriesId: 1 }])
    // The series is read again, so the season is no longer wanted.
    await expect(await seasonOf(canvas, 'Season 2').findByText('Not wanted')).toBeVisible()
    await expect(seasonOf(canvas, 'Season 2').queryByRole('button', { name: 'Remove Season 2' })).toBeNull()
    await expect(canvas.queryByRole('dialog')).toBeNull()
    await expect(seasonOf(canvas, 'Season 1').getByRole('button', { name: 'Remove Season 1' })).toBeVisible()
  }}
>
  {@render seriesView(removal)}
</Story>

<Story
  name="Stale and shared preview"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    staleRemovals = 0
    stalePreviews = 0
    stale.reset()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Season 2' }))
    const dialog = await dialogOf(canvas, 'Remove Season 2 from Severance?')
    await expect(dialog.getByText(/A video listed here is shared with another season\./)).toBeVisible()
    await expect(dialog.getAllByRole('listitem').map((item) => item.textContent)).toEqual([seasonPaths[0]])

    // The server rejects the preview: the dialog shows a new one, and nothing was removed.
    await userEvent.click(dialog.getByRole('button', { name: 'Remove season' }))
    await expect(await dialog.findByText(/The files changed since this list was made/)).toBeVisible()
    await expect(dialog.getAllByRole('listitem').map((item) => item.textContent)).toEqual(seasonPaths)
    await expect(dialog.getByText(/shared with another season/)).toBeVisible()
    await expect(stale.previewRemoveSeason).toHaveBeenCalledTimes(2)
    await expect(canvas.getByRole('button', { name: 'Remove Season 2' })).toBeVisible()
    await expect(stale.getSeries).toHaveBeenCalledTimes(1)

    // Only the new confirmation sends the new token.
    await userEvent.click(dialog.getByRole('button', { name: 'Remove season' }))
    await toastOf(canvas, 'Removed Season 2 from Severance')
    await expect(requests(stale.removeSeason)).toMatchObject([
      { previewToken: 'first', seasonNumber: 2, seriesId: 1 },
      { previewToken: 'second', seasonNumber: 2, seriesId: 1 },
    ])
    await expect(canvas.queryByRole('dialog')).toBeNull()
  }}
>
  {@render seriesView(stale)}
</Story>

<Story
  name="Partial deletion"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => partial.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Season 2' }))
    const dialog = await dialogOf(canvas, 'Remove Season 2 from Severance?')
    await userEvent.click(dialog.getByRole('button', { name: 'Remove season' }))

    // The error shows, the dialog closes and the series is read again with its new issue.
    await toastOf(
      canvas,
      'Season 2 was not fully removed: Something went wrong. could not remove every file or save the season removal; check the series and Issues'
    )
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await waitFor(() => expect(partial.getSeries).toHaveBeenCalledTimes(2))
    await expect(await canvas.findByText('Could not remove file: permission denied')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#9')
    await expect(seasonOf(canvas, 'Season 2').getByText('Not wanted')).toBeVisible()
  }}
>
  {@render seriesView(partial)}
</Story>

<Story
  name="Preview fails"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => unpreviewable.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Remove Season 2' }))
    await toastOf(canvas, 'Cannot remove Season 2: Something went wrong. library root is unavailable')
    await expect(canvas.queryByRole('dialog')).toBeNull()
    await expect(unpreviewable.removeSeason).not.toHaveBeenCalled()
    await expect(canvas.getByRole('button', { name: 'Remove Season 2' })).toBeEnabled()
  }}
>
  {@render seriesView(unpreviewable)}
</Story>
