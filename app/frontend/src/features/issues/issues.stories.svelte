<script module lang="ts">
  import { page } from '$app/state'
  import { create } from '@bufbuild/protobuf'
  import { timestampFromDate } from '@bufbuild/protobuf/wkt'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import type { ConnectRouter } from '@connectrpc/connect'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
  import type { ConfirmCoverageRequest, ResolveRemovalRequest } from '@/gen/armadarr/v1/download_activity_pb'
  import { IssueSchema, IssueService } from '@/gen/armadarr/v1/issues_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import {
    LibraryAddDefaultsSchema,
    LibraryMediaKind,
    LibraryService,
    LibrarySettingsService,
    RootFolderSchema,
    TitleSearchResultSchema,
  } from '@/gen/armadarr/v1/library_pb'
  import type { DeleteIssueFileRequest, MatchFolderRequest, SearchTitlesRequest } from '@/gen/armadarr/v1/library_pb'
  import { ProfileMediaKind, ProfileService } from '@/gen/armadarr/v1/profiles_pb'
  import { setLocale } from '@/lib/paraglide/runtime'

  import IssueDisplay from './issue-display.svelte'
  import Issues from './issues.svelte'

  const { Story } = defineMeta({ component: Issues, parameters: { layout: 'padded' }, title: 'Features/Issues' })

  const minutesAgo = (minutes: number) => timestampFromDate(new Date(Date.now() - minutes * 60_000))

  interface IssueFields {
    dismissed?: boolean
    id: number
    minutes: number
    params?: Record<string, string>
    reason?: string
    scope?: string
    source: string
    subject: string
    title?: string
  }

  const issueFixture = ({ dismissed = false, id, minutes, params, reason = 'other', scope = 'run', source, subject, title }: IssueFields) =>
    create(IssueSchema, {
      dismissedAt: dismissed ? minutesAgo(1) : undefined,
      firstSeenAt: minutesAgo(minutes),
      id,
      params,
      reason,
      scope,
      source,
      subject,
      title,
    })

  const unreachableText = 'Seedbox is unreachable: dial tcp 10.0.0.12:8080: connection refused'
  const unknownText = 'Details for this issue are unavailable.'
  const unreachable = issueFixture({
    id: 1,
    minutes: 12,
    params: { error: 'dial tcp 10.0.0.12:8080: connection refused', name: 'Seedbox' },
    reason: 'client_unreachable',
    scope: '7',
    source: 'downloads.poller',
    subject: '7',
  })
  const guideError = 'GET https://codeload.github.com/TRaSH-Guides/Guides/tar.gz/refs/heads/master: 503 Service Unavailable'
  const guideText = `Could not download the TRaSH guide: ${guideError}`
  const guide = issueFixture({
    id: 2,
    minutes: 3 * 60,
    params: { error: guideError },
    reason: 'guide_unavailable',
    source: 'profiles.sync',
    subject: 'guide',
  })
  const scanFailureText = 'The library root /mnt/media could not be read: permission denied.'
  const scanFailure = issueFixture({
    id: 3,
    minutes: 2 * 24 * 60,
    params: { error: 'permission denied' },
    reason: 'root_folder_unreadable',
    source: 'library.scan',
    subject: '/mnt/media',
  })
  const unlabeled = issueFixture({
    id: 4,
    minutes: 5 * 24 * 60,
    source: 'example.source',
    subject: 'odd',
  })
  const dismissed = issueFixture({
    dismissed: true,
    id: 7,
    minutes: 60,
    reason: 'unmatched_folder',
    scope: 'root-1',
    source: 'library.scan',
    subject: '/mnt/media/Notes',
  })

  interface Seed {
    issues: readonly Issue[]
  }

  /**
   * The generated issue service over a router transport, with an issue store that lists newest first and
   * hides dismissed issues unless asked, as the server does.
   */
  const stubIssues = ({ issues }: Seed, register?: (router: ConnectRouter) => void) => {
    let stored = [...issues]

    const listIssues = fn(async ({ includeDismissed }: { includeDismissed: boolean }) => ({
      issues: stored
        .filter((issue) => includeDismissed || issue.dismissedAt === undefined)
        .toSorted((first, second) => Number(second.firstSeenAt?.seconds ?? 0n) - Number(first.firstSeenAt?.seconds ?? 0n)),
    }))
    const setDismissed = (id: number, on: boolean) => {
      const current = stored.find((issue) => issue.id === id)
      if (current === undefined) {
        throw new ConnectError('issue not found', Code.NotFound)
      }
      stored = stored.map((issue) => (issue === current ? create(IssueSchema, { ...issue, dismissedAt: on ? minutesAgo(0) : undefined }) : issue))
    }
    const dismissIssue = fn(async ({ id }: { id: number }) => {
      setDismissed(id, true)
      return {}
    })
    const restoreIssue = fn(async ({ id }: { id: number }) => {
      setDismissed(id, false)
      return {}
    })

    const transport = createRouterTransport((router) => {
      router.service(IssueService, { dismissIssue, listIssues, restoreIssue })
      register?.(router)
    })

    return {
      client: createClient(IssueService, transport),
      dismissIssue,
      listIssues,
      /** The source reconciles its scope empty: the issue is gone. */
      remove(id: number) {
        stored = stored.filter((issue) => issue.id !== id)
      },
      reset() {
        stored = [...issues]
        for (const mock of [listIssues, dismissIssue, restoreIssue]) {
          mock.mockReset()
        }
      },
      restoreIssue,
      transport,
    }
  }

  /** The colour a design token resolves to, as the browser reports it for `property`. */
  const tokenColor = (token: string, property: 'background-color' | 'color') => {
    const probe = document.createElement('span')
    probe.style.setProperty(property, `var(${token})`)
    document.body.append(probe)
    const resolved = getComputedStyle(probe).getPropertyValue(property)
    probe.remove()
    return resolved
  }

  const rowOf = (canvas: ReturnType<typeof within>, text: string | RegExp) => {
    const row = canvas.getByText(text).closest('li')
    if (row === null) {
      throw new Error(`no row for ${String(text)}`)
    }
    return within(row)
  }

  /** Whether each element comes after the one before it in the document. */
  const inOrder = (elements: readonly HTMLElement[]) =>
    elements.every(
      (element, index) => index === 0 || Boolean(elements[index - 1]?.compareDocumentPosition(element) & Node.DOCUMENT_POSITION_FOLLOWING)
    )

  const lifeOfPi = issueFixture({
    id: 20,
    minutes: 30,
    reason: 'unmatched_folder',
    scope: '2/titles',
    source: 'library.scan',
    subject: '/mnt/media/movies/Life of Pi (2012) {tmdb-999999}',
  })
  const fleabag = issueFixture({
    id: 21,
    minutes: 40,
    reason: 'unmatched_folder',
    scope: '5/titles',
    source: 'library.scan',
    subject: '/mnt/media/series/Fleabag (2016) [tvdbid-318408]',
  })

  const movieRoot = create(RootFolderSchema, { id: 2, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/media/movies' })
  const seriesRoot = create(RootFolderSchema, { id: 5, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/media/series' })

  // Neither default is the first profile by name, so a prefilled select shows the defaults were read.
  const profilesOf = {
    [ProfileMediaKind.MOVIE]: [
      { id: 12, name: 'Remux-2160p' },
      { id: 11, name: 'HD Bluray + WEB' },
    ],
    [ProfileMediaKind.SERIES]: [
      { id: 21, name: 'WEB-1080p' },
      { id: 22, name: 'WEB-2160p' },
    ],
  }

  const titleOf = (tmdbId: number, title: string, year: number, libraryId = 0) => create(TitleSearchResultSchema, { libraryId, title, tmdbId, year })

  /** What TMDB answers for the searches the stories make, keyed by kind, query and year. Anything else finds nothing. */
  const tmdb = new Map([
    [
      `${LibraryMediaKind.MOVIE}/Life of Pi/2012`,
      [titleOf(87_827, 'Life of Pi', 2012), titleOf(777, 'Life of Pi: The Making Of', 2012, 4), titleOf(583, 'Life of Brian', 1979)],
    ],
    [`${LibraryMediaKind.SERIES}/Fleabag/2016`, [titleOf(67_070, 'Fleabag', 2016)]],
    [`${LibraryMediaKind.SERIES}/Killing Eve/0`, [titleOf(73_021, 'Killing Eve', 2018)]],
  ])

  /** The Issues stub with the services Match folder calls, over the same transport. */
  const stubMatching = (issues: readonly Issue[]) => {
    const searchTitles = fn(async ({ mediaKind, query, year }: SearchTitlesRequest) => ({ titles: tmdb.get(`${mediaKind}/${query}/${year}`) ?? [] }))
    const matchFolder = fn(async (_request: MatchFolderRequest) => ({ id: 1 }))
    const base = stubIssues({ issues }, ({ service }) => {
      service(LibraryService, { matchFolder, searchTitles })
      service(LibrarySettingsService, {
        getAddDefaults: () => ({
          defaults: create(LibraryAddDefaultsSchema, {
            movie: { qualityProfileId: 12, rootFolderId: 2 },
            series: { qualityProfileId: 22, rootFolderId: 5 },
          }),
        }),
        listRootFolders: () => ({ rootFolders: [movieRoot, seriesRoot] }),
      })
      service(ProfileService, { listQualityProfiles: ({ mediaKind }) => ({ profiles: profilesOf[mediaKind as keyof typeof profilesOf] ?? [] }) })
    })
    return {
      ...base,
      matchFolder,
      matching: {
        library: createClient(LibraryService, base.transport),
        profiles: createClient(ProfileService, base.transport),
        settings: createClient(LibrarySettingsService, base.transport),
      },
      reset() {
        base.reset()
        searchTitles.mockClear()
        matchFolder.mockReset()
        matchFolder.mockResolvedValue({ id: 1 })
      },
      searchTitles,
    }
  }

  const poster = issueFixture({
    id: 30,
    minutes: 20,
    params: { location: 'title' },
    reason: 'unexpected_file',
    scope: '2/titles',
    source: 'library.scan',
    subject: '/mnt/media/movies/Past Lives (2023) {tmdb-666277}/poster.jpg',
  })
  const secondCopy = issueFixture({
    id: 31,
    minutes: 25,
    params: { kind: 'series' },
    reason: 'ambiguous',
    scope: '5/titles',
    source: 'library.scan',
    subject: '/mnt/media/series/Severance (2022) {tmdb-95396}/Season 02/Severance (2022) - S02E09 - Episode 9.mkv',
  })
  const twoVideos = issueFixture({
    id: 32,
    minutes: 35,
    params: { kind: 'movie' },
    reason: 'ambiguous',
    scope: '2/titles',
    source: 'library.scan',
    subject: '/mnt/media/movies/Two Files (2001) {tmdb-11}',
  })

  /** The Issues stub with the library service Delete file calls, which clears the issue as the server does. */
  const stubDeleting = (issues: readonly Issue[]) => {
    const deleteIssueFile = fn(async ({ issueId }: DeleteIssueFileRequest) => {
      base.remove(issueId)
      return {}
    })
    const base = stubIssues({ issues }, ({ service }) => service(LibraryService, { deleteIssueFile }))
    return {
      ...base,
      deleteIssueFile,
      files: createClient(LibraryService, base.transport),
      reset() {
        base.reset()
        deleteIssueFile.mockClear()
      },
    }
  }
  const strayDelete = stubDeleting([poster, secondCopy, twoVideos])
  const refusedDelete = stubDeleting([poster])

  const settle = () => new Promise<void>((resolve) => setTimeout(resolve, 100))

  const base = [unreachable, guide, scanFailure, unlabeled, dismissed]
  const overview = stubIssues({ issues: base })
  const listing = stubIssues({ issues: base })
  const dismissal = stubIssues({ issues: base })
  const vanished = stubIssues({ issues: base })
  const failing = stubIssues({ issues: base })
  const targeted = stubIssues({ issues: base })
  const unlisted = stubIssues({ issues: base })
  const targetedActive = stubIssues({ issues: base })
  const slowRetry = stubIssues({ issues: base })
  const staleRead = Promise.withResolvers<{ issues: Issue[] }>()
  const empty = stubIssues({ issues: [] })
  const onlyDismissed = stubIssues({ issues: [dismissed] })
  const broken = stubIssues({ issues: base })
  const narrow = stubIssues({ issues: base })

  const filler = Array.from({ length: 14 }, (_unused, index) =>
    issueFixture({
      id: 100 + index,
      minutes: 1000 + index,
      source: 'library.scan',
      subject: `/filler/${index}`,
    })
  )
  const lastOfMany = issueFixture({
    dismissed: true,
    id: 8,
    minutes: 100_000,
    source: 'library.scan',
    subject: '/far',
  })
  const long = stubIssues({ issues: [...filler, lastOfMany] })
  const lifeOfPiMatch = stubMatching([lifeOfPi, fleabag, scanFailure])
  const otherSearchMatch = stubMatching([lifeOfPi, fleabag, scanFailure])
  const takenMatch = stubMatching([lifeOfPi, fleabag, scanFailure])

  const noteIssue = issueFixture({
    id: 9,
    minutes: 2,
    params: { error: 'connection refused', name: 'Seedbox' },
    reason: 'client_unreachable',
    scope: '7',
    source: 'downloads.poller',
    subject: '7',
  })
  const dismissedNote = issueFixture({ dismissed: true, id: 10, minutes: 2, source: 'library.scan', subject: 's' })

  const pendingHash = 'c3a789cbea09'
  const pendingWest = issueFixture({
    id: 51,
    minutes: 2,
    params: {
      client: 'Seedbox West',
      clientId: '7',
      episodes: 'S01E02, S01E04',
      release: 'Station.S01E02E04.WEB',
      title: 'Station (2021)',
    },
    reason: 'pending_removal_with_episodes',
    scope: '7',
    source: 'downloads.activity',
    subject: pendingHash,
  })
  const pendingEast = issueFixture({
    id: 52,
    minutes: 1,
    params: { client: 'Seedbox East', clientId: '8', kind: 'movie', release: 'Night.Train.2024.BluRay', title: 'Night Train (2024)' },
    reason: 'pending_removal',
    scope: '8',
    source: 'downloads.activity',
    subject: pendingHash,
  })
  const pendingReplacement = create(IssueSchema, {
    ...pendingWest,
    id: 53,
    params: { ...pendingWest.params, episodes: 'S02E01', release: 'Station.S02E01.WEB' },
  })

  const stubRemovals = () => {
    const resolveRemoval = fn(async (request: ResolveRemovalRequest) => {
      seededIssues.remove(request.issueId)
      return {}
    })
    const seededIssues = stubIssues({ issues: [pendingWest, pendingEast] }, (router) => router.service(DownloadActivityService, { resolveRemoval }))
    return {
      ...seededIssues,
      activity: createClient(DownloadActivityService, seededIssues.transport),
      reset() {
        resolveRemoval.mockReset()
        seededIssues.reset()
      },
      resolveRemoval,
    }
  }
  const ambiguousHash = 'Seedbox:Opaque-Hash'
  const ambiguous = issueFixture({
    id: 61,
    minutes: 2,
    params: { name: 'Arrival.2016.1080p' },
    reason: 'ambiguous_download',
    scope: '7',
    source: 'downloads.activity',
    subject: ambiguousHash,
  })
  const ambiguousReplacement = create(IssueSchema, {
    ...ambiguous,
    id: 62,
    params: { name: 'Changed.Release' },
  })
  const coverageLibrary = stubLibrary({
    movies: [{ summary: { id: 97, title: 'Arrival', year: 2016 } }],
    series: [
      {
        seasons: [
          {
            episodes: [
              { id: 51, number: 1, title: 'First' },
              { id: 52, number: 2, title: 'Second' },
            ],
            number: 1,
            selected: true,
          },
          { episodes: [{ id: 61, number: 1, title: 'Opener' }], number: 2 },
        ],
        summary: { id: 42, title: 'Example show' },
      },
    ],
  })
  const stubCoverage = () => {
    const confirmCoverage = fn(async (request: ConfirmCoverageRequest) => {
      seeded.remove(request.issueId)
      return {}
    })
    const seeded = stubIssues({ issues: [ambiguous] }, (router) => router.service(DownloadActivityService, { confirmCoverage }))
    return {
      ...seeded,
      activity: createClient(DownloadActivityService, seeded.transport),
      confirmCoverage,
      reset() {
        confirmCoverage.mockReset()
        seeded.reset()
        coverageLibrary.reset()
      },
    }
  }
  const coverageMovie = stubCoverage()
  const coverageEpisodes = stubCoverage()
  const coverageStale = stubCoverage()
  const openCoverage = async (canvas: ReturnType<typeof within>) => {
    await userEvent.click(await canvas.findByRole('button', { name: 'Confirm coverage' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Confirm download coverage' }))
    await dialog.findByRole('combobox', { name: 'Library title' })
    return dialog
  }
  const telegramRefused = issueFixture({
    id: 70,
    minutes: 4,
    params: { error: 'Unauthorized', status: '401' },
    reason: 'telegram_refused',
    scope: 'send',
    source: 'notifications.telegram',
    subject: 'Telegram',
  })
  const missingSubtitles = stubIssues({
    issues: [81, 82].map((id) =>
      issueFixture({
        id,
        minutes: 2,
        params: { alert: 'false', language: 'en', media_file_id: String(id), tmdb_id: '600' },
        reason: 'missing_subtitle',
        scope: 'series/7',
        source: 'subtitles.search',
        subject: id === 81 ? '/tv/episode.mkv' : '/tv/other.mkv',
        title: id === 81 ? undefined : 'Severance (2022)',
      })
    ),
  })
  const refusedEnglish = stubIssues({ issues: [telegramRefused] })
  const refusedFrench = stubIssues({ issues: [telegramRefused] })
  const pending = stubRemovals()
  const pendingChanged = stubRemovals()
</script>

<Story name="Overview" asChild beforeEach={() => overview.reset()}>
  <Issues client={overview.client} />
</Story>

<Story
  name="Missing subtitles name the title and language and open the corresponding video"
  asChild
  beforeEach={() => missingSubtitles.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('Severance (2022)')
    // A title replaces the path. An issue without one keeps its path.
    await expect(canvas.queryByText('/tv/other.mkv')).toBeNull()
    await expect(canvas.getByText('/tv/episode.mkv')).toBeVisible()
    const second = rowOf(canvas, 'Severance (2022)')
    await expect(second.getByText('No English subtitle found for this video.')).toBeVisible()
    await expect(second.getByText(/^Subtitle search ·/)).toBeVisible()
    await expect(second.getByRole('link', { name: 'Open file' })).toHaveAttribute('href', '/tv/600?media=82')
  }}
>
  <Issues client={missingSubtitles.client} />
</Story>

<Story
  name="List"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => listing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Issues' })).toBeVisible()
    await canvas.findByText(unreachableText)
    // Newest first, and the dismissed one is not listed.
    await expect(canvas.getAllByRole('listitem')).toHaveLength(4)
    await expect(inOrder([unreachableText, guideText, scanFailureText, unknownText].map((message) => canvas.getByText(message)))).toBe(true)
    await expect(canvas.queryByText(dismissed.subject)).toBeNull()
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()

    const client = rowOf(canvas, unreachableText)
    await expect(client.getByText('7')).toBeVisible()
    await expect(client.getByText('Download clients · 12 min ago')).toBeVisible()
    await expect(client.getByRole('link', { name: 'Edit client' })).toHaveAttribute('href', '/settings/download-clients?edit=7')
    await expect(client.getByRole('button', { name: 'Dismiss' })).toBeVisible()

    const sync = rowOf(canvas, guideText)
    await expect(sync.getByText('TRaSH guide sync · 3 h ago')).toBeVisible()
    await expect(sync.getByRole('link', { name: 'Open profiles' })).toHaveAttribute('href', '/settings/profiles')

    const scan = rowOf(canvas, scanFailureText)
    await expect(scan.getByText('Library scan · 2 d ago')).toBeVisible()
    await expect(scan.queryByRole('link')).toBeNull()
    const other = rowOf(canvas, unknownText)
    await expect(other.getByText('example.source · 5 d ago')).toBeVisible()
    await expect(other.queryByRole('link')).toBeNull()

    // The screen shows every issue, so none of them links to itself.
    await expect(canvas.queryByRole('link', { name: 'View issue' })).toBeNull()
    await expect(listing.listIssues).toHaveBeenCalledTimes(1)
    const failureMark = client.getByText(unreachableText)
    await expect(failureMark).toBeVisible()
  }}
>
  <Issues client={listing.client} />
</Story>

<Story
  name="Opening a dismissed issue"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    targeted.reset()
    page.url = new URL('/issues#7', location.origin)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = await waitFor(() => rowOf(canvas, dismissed.subject))
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).toBeChecked()
    const item = canvas.getByText(dismissed.subject).closest('li')
    await expect(item).toHaveAttribute('aria-current', 'location')
    await expect(getComputedStyle(item as HTMLElement).backgroundColor).toBe(tokenColor('--accent-soft', 'background-color'))
    await expect(row.getByText('Dismissed')).toBeVisible()
    await expect(row.getByRole('button', { name: 'Restore' })).toBeVisible()
    const marked = canvas.getAllByRole('listitem').filter((li) => li.hasAttribute('aria-current'))
    await expect(marked).toHaveLength(1)
  }}
>
  <Issues client={targeted.client} target={page.url.hash.slice(1)} />
</Story>

<Story
  name="Dismissing the issue that was opened"
  asChild
  tags={['!dev']}
  beforeEach={() => targetedActive.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guideText).then(() => guideText))
    await expect(canvas.getByText(guideText).closest('li')).toHaveAttribute('aria-current', 'location')
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guideText)).toBeNull())
    await expect(targetedActive.listIssues).toHaveBeenCalledTimes(2)
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()
    await expect(canvas.getByText(unreachableText)).toBeVisible()
  }}
>
  <Issues client={targetedActive.client} target={String(guide.id)} />
</Story>

<Story
  name="Opening an issue that is not listed"
  asChild
  tags={['!dev']}
  beforeEach={() => unlisted.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText(unreachableText)
    await expect(canvas.getByRole('checkbox', { name: 'Show dismissed' })).not.toBeChecked()
    await expect(canvas.getAllByRole('listitem').some((li) => li.hasAttribute('aria-current'))).toBe(false)
  }}
>
  <Issues client={unlisted.client} target="not-an-id" />
</Story>

<Story
  name="Opening an issue far down the list"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => long.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const item = (await waitFor(() => canvas.getByText(lastOfMany.subject))).closest('li') as HTMLElement
    await expect(item).toHaveAttribute('aria-current', 'location')
    await waitFor(() => {
      const box = item.getBoundingClientRect()
      expect(box.top).toBeGreaterThanOrEqual(0)
      expect(box.bottom).toBeLessThanOrEqual(window.innerHeight)
    })
  }}
>
  <Issues client={long.client} target={String(lastOfMany.id)} />
</Story>

<Story
  name="Dismissing and restoring"
  asChild
  tags={['!dev']}
  beforeEach={() => dismissal.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guideText).then(() => guideText))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guideText)).toBeNull())
    await expect(dismissal.dismissIssue).toHaveBeenCalledTimes(1)
    await expect(dismissal.dismissIssue.mock.calls[0]?.[0]?.id).toBe(guide.id)
    await expect(dismissal.restoreIssue).not.toHaveBeenCalled()
    await expect(canvas.getByText(unreachableText)).toBeVisible()

    await userEvent.click(canvas.getByRole('checkbox', { name: 'Show dismissed' }))
    const dismissedRow = rowOf(canvas, guideText)
    await expect(dismissedRow.getByText('Dismissed')).toBeVisible()
    await expect(dismissedRow.queryByRole('button', { name: 'Dismiss' })).toBeNull()
    await userEvent.click(dismissedRow.getByRole('button', { name: 'Restore' }))
    await waitFor(() => expect(rowOf(canvas, guideText).queryByText('Dismissed')).toBeNull())
    await expect(dismissal.restoreIssue).toHaveBeenCalledTimes(1)
    await expect(dismissal.restoreIssue.mock.calls[0]?.[0]?.id).toBe(guide.id)
    await expect(rowOf(canvas, guideText).getByRole('button', { name: 'Dismiss' })).toBeVisible()
  }}
>
  <Issues client={dismissal.client} />
</Story>

<Story
  name="Dismissing an issue the source already cleared"
  asChild
  tags={['!dev']}
  beforeEach={() => vanished.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = rowOf(canvas, await canvas.findByText(guideText).then(() => guideText))
    vanished.remove(guide.id)
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guideText)).toBeNull())
    await expect(vanished.listIssues).toHaveBeenCalledTimes(2)
    await expect(canvas.queryByRole('alert')).toBeNull()
    await expect(canvas.getByText(unreachableText)).toBeVisible()
  }}
>
  <Issues client={vanished.client} />
</Story>

<Story
  name="Dismiss failing"
  asChild
  tags={['!dev']}
  beforeEach={() => failing.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    failing.dismissIssue.mockImplementationOnce(() => {
      throw new ConnectError('database busy', Code.Unavailable)
    })
    const row = rowOf(canvas, await canvas.findByText(guideText).then(() => guideText))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    const alert = await row.findByRole('alert')
    await expect(alert).toHaveTextContent('database busy')
    await expect(alert).not.toHaveTextContent('unavailable')
    await expect(getComputedStyle(alert).color).toBe(tokenColor('--fail', 'color'))
    await expect(canvas.getByText(guideText)).toBeVisible()
    await expect(row.getByRole('button', { name: 'Dismiss' })).toBeEnabled()
    await expect(failing.listIssues).toHaveBeenCalledTimes(1)
  }}
>
  <Issues client={failing.client} />
</Story>

<Story
  name="Nothing needs attention"
  asChild
  tags={['!dev']}
  beforeEach={() => empty.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Nothing needs attention' })).toBeVisible()
    await expect(canvas.queryByRole('listitem')).toBeNull()
  }}
>
  <Issues client={empty.client} />
</Story>

<Story
  name="Only dismissed issues"
  asChild
  tags={['!dev']}
  beforeEach={() => onlyDismissed.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'Nothing needs attention' })).toBeVisible()
    await userEvent.click(canvas.getByRole('checkbox', { name: 'Show dismissed' }))
    await expect(canvas.getByText(dismissed.subject)).toBeVisible()
    await expect(canvas.queryByRole('heading', { name: 'Nothing needs attention' })).toBeNull()
  }}
>
  <Issues client={onlyDismissed.client} />
</Story>

<Story
  name="Slow retry after a dismissal"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    slowRetry.reset()
    // The first read fails, the second hangs and the rest answer at once.
    slowRetry.listIssues
      .mockImplementationOnce(() => {
        throw new ConnectError('database down', Code.Unavailable)
      })
      .mockImplementationOnce(() => staleRead.promise)
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Try again' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    const row = rowOf(canvas, await canvas.findByText(guideText).then(() => guideText))
    await userEvent.click(row.getByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(canvas.queryByText(guideText)).toBeNull())

    // The hanging read answers last, with the list as it was before the dismissal.
    staleRead.resolve({ issues: [unreachable, guide] })
    await settle()
    await expect(canvas.queryByText(guideText)).toBeNull()
    await expect(canvas.getByText(unreachableText)).toBeVisible()
  }}
>
  <Issues client={slowRetry.client} />
</Story>

<Story
  name="Listing failing"
  asChild
  tags={['!dev']}
  beforeEach={() => broken.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    broken.listIssues.mockImplementationOnce(() => {
      throw new ConnectError('database down', Code.Unavailable)
    })
    await expect(await canvas.findByText('Something went wrong. database down')).toBeVisible()
    await expect(canvas.queryByRole('listitem')).toBeNull()
    await userEvent.click(canvas.getByRole('button', { name: 'Try again' }))
    await expect(await canvas.findByText(unreachableText)).toBeVisible()
    await expect(canvas.queryByText('Something went wrong. database down')).toBeNull()
  }}
>
  <Issues client={broken.client} />
</Story>

<Story
  name="Narrow list"
  asChild
  tags={['!dev']}
  globals={phone}
  beforeEach={() => narrow.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await canvas.findByText(guideText)
    await expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)
    const row = rowOf(canvas, guideText)
    const button = row.getByRole('button', { name: 'Dismiss' }).getBoundingClientRect()
    await expect(button.right).toBeLessThanOrEqual(window.innerWidth)
  }}
>
  <Issues client={narrow.client} />
</Story>

<Story
  name="Matching a folder"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => lifeOfPiMatch.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText(lifeOfPi.subject)
    // Only a folder the scan could not match offers it.
    await expect(rowOf(canvas, scanFailureText).queryByRole('button', { name: 'Match folder' })).toBeNull()
    await userEvent.click(rowOf(canvas, lifeOfPi.subject).getByRole('button', { name: 'Match folder' }))

    const dialog = within(await canvas.findByRole('dialog', { name: 'Match folder' }))
    await waitFor(() => expect(dialog.getByText(lifeOfPi.subject)).toBeVisible())
    // The folder's id token and year are not part of the title searched, and the root's kind picks the catalogue.
    await expect(await dialog.findByRole('textbox', { name: 'Title' })).toHaveValue('Life of Pi')
    await expect(dialog.getByRole('textbox', { name: 'Year' })).toHaveValue('2012')
    await expect(lifeOfPiMatch.searchTitles).toHaveBeenCalledTimes(1)
    await expect(lifeOfPiMatch.searchTitles.mock.calls[0]?.[0]).toMatchObject({ mediaKind: LibraryMediaKind.MOVIE, query: 'Life of Pi', year: 2012 })

    // The first result is preselected, and the profile is the default's, not the first by name.
    await expect(await dialog.findByRole('radio', { name: /^Life of Pi \(2012\)/ })).toBeChecked()
    await expect(dialog.getByRole('radio', { name: /^Life of Pi: The Making Of/ })).not.toBeChecked()
    await expect(dialog.getByText('Already in the library')).toBeVisible()
    await expect(dialog.getByRole('combobox', { name: 'Quality profile' })).toHaveDisplayValue('Remux-2160p')

    await userEvent.click(dialog.getByRole('button', { name: 'Use this match' }))
    await waitFor(() => expect(lifeOfPiMatch.matchFolder).toHaveBeenCalledTimes(1))
    await expect(lifeOfPiMatch.matchFolder.mock.calls[0]?.[0]).toMatchObject({
      folderName: 'Life of Pi (2012) {tmdb-999999}',
      qualityProfileId: 12,
      rootFolderId: 2,
      tmdbId: 87_827,
    })
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(lifeOfPiMatch.listIssues).toHaveBeenCalledTimes(2)
  }}
>
  <Issues client={lifeOfPiMatch.client} matching={lifeOfPiMatch.matching} />
</Story>

<Story
  name="Matching a folder after another search"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => otherSearchMatch.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(
      rowOf(canvas, await canvas.findByText(fleabag.subject).then(() => fleabag.subject)).getByRole('button', { name: 'Match folder' })
    )
    const dialog = within(await canvas.findByRole('dialog', { name: 'Match folder' }))
    await expect(await dialog.findByRole('radio', { name: /^Fleabag \(2016\)/ })).toBeChecked()
    await expect(otherSearchMatch.searchTitles.mock.calls[0]?.[0]).toMatchObject({ mediaKind: LibraryMediaKind.SERIES, query: 'Fleabag', year: 2016 })
    await expect(dialog.getByRole('combobox', { name: 'Quality profile' })).toHaveDisplayValue('WEB-2160p')

    const confirm = dialog.getByRole('button', { name: 'Use this match' })
    await userEvent.clear(dialog.getByRole('textbox', { name: 'Title' }))
    await expect(confirm).toBeDisabled()
    await expect(await dialog.findByText('No TMDB result.', { exact: false })).toBeVisible()
    await expect(confirm).toBeDisabled()
    await userEvent.type(dialog.getByRole('textbox', { name: 'Title' }), 'Killing Eve')
    await userEvent.clear(dialog.getByRole('textbox', { name: 'Year' }))
    const killingEve = await dialog.findByRole('radio', { name: /^Killing Eve \(2018\)/ })
    await expect(otherSearchMatch.searchTitles.mock.calls.at(-1)?.[0]).toMatchObject({
      mediaKind: LibraryMediaKind.SERIES,
      query: 'Killing Eve',
      year: 0,
    })
    // A new search never picks a title for the operator.
    await expect(dialog.queryByRole('radio', { name: /^Fleabag/ })).toBeNull()
    await expect(killingEve).not.toBeChecked()
    await expect(dialog.getByRole('button', { name: 'Use this match' })).toBeDisabled()

    await userEvent.click(killingEve)
    await userEvent.click(dialog.getByRole('button', { name: 'Use this match' }))
    await waitFor(() => expect(otherSearchMatch.matchFolder).toHaveBeenCalledTimes(1))
    // The name sent is the folder's own, whatever was searched.
    await expect(otherSearchMatch.matchFolder.mock.calls[0]?.[0]).toMatchObject({
      folderName: 'Fleabag (2016) [tvdbid-318408]',
      qualityProfileId: 22,
      rootFolderId: 5,
      tmdbId: 73_021,
    })
  }}
>
  <Issues client={otherSearchMatch.client} matching={otherSearchMatch.matching} />
</Story>

<Story
  name="Matching a folder refused"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => takenMatch.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    takenMatch.matchFolder.mockRejectedValueOnce(new ConnectError('the title already has a folder', Code.AlreadyExists))
    await userEvent.click(
      rowOf(canvas, await canvas.findByText(lifeOfPi.subject).then(() => lifeOfPi.subject)).getByRole('button', { name: 'Match folder' })
    )
    const dialog = within(await canvas.findByRole('dialog', { name: 'Match folder' }))
    await userEvent.click(await dialog.findByRole('button', { name: 'Use this match' }))
    const alert = await dialog.findByRole('alert')
    await expect(alert).toHaveTextContent('the title already has a folder')
    await expect(alert).not.toHaveTextContent('already_exists')
    // The dialog stays for another pick, and the issue stays listed.
    await expect(dialog.getByRole('button', { name: 'Use this match' })).toBeEnabled()
    await expect(takenMatch.listIssues).toHaveBeenCalledTimes(1)
  }}
>
  <Issues client={takenMatch.client} matching={takenMatch.matching} />
</Story>

<Story
  name="Deleting a file"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => strayDelete.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('File is not accounted for by the library.')
    await expect(rowOf(canvas, 'A named episode already has a video.').getByRole('button', { name: 'Delete file' })).toBeVisible()
    // The folder holding several videos is not one file.
    await expect(rowOf(canvas, 'More than one video in the movie folder.').queryByRole('button', { name: 'Delete file' })).toBeNull()
    await userEvent.click(rowOf(canvas, 'File is not accounted for by the library.').getByRole('button', { name: 'Delete file' }))

    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete file?' }))
    await waitFor(() => expect(dialog.getByText(poster.subject)).toBeVisible())
    await expect(strayDelete.deleteIssueFile).not.toHaveBeenCalled()
    await userEvent.click(dialog.getByRole('button', { name: 'Delete file' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(strayDelete.deleteIssueFile).toHaveBeenCalledTimes(1)
    await expect(strayDelete.deleteIssueFile.mock.calls[0]?.[0]?.issueId).toBe(poster.id)
    await expect(canvas.queryByText('File is not accounted for by the library.')).toBeNull()
    await expect(strayDelete.listIssues).toHaveBeenCalledTimes(2)
  }}
>
  <Issues client={strayDelete.client} files={strayDelete.files} />
</Story>

<Story
  name="Deleting a file refused"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => refusedDelete.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    refusedDelete.deleteIssueFile.mockRejectedValueOnce(new ConnectError('the file is catalogued', Code.FailedPrecondition))
    await userEvent.click(
      rowOf(
        canvas,
        await canvas.findByText('File is not accounted for by the library.').then(() => 'File is not accounted for by the library.')
      ).getByRole('button', { name: 'Delete file' })
    )
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete file?' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Delete file' }))
    const alert = await dialog.findByRole('alert')
    await expect(alert).toHaveTextContent('the file is catalogued')
    await expect(alert).not.toHaveTextContent('failed_precondition')
    await expect(dialog.getByRole('button', { name: 'Delete file' })).toBeEnabled()
    await expect(refusedDelete.listIssues).toHaveBeenCalledTimes(1)
  }}
>
  <Issues client={refusedDelete.client} files={refusedDelete.files} />
</Story>

<Story
  name="Pending removals on distinct clients"
  asChild
  globals={desktop}
  beforeEach={() => pending.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText(/Client: Seedbox West/)
    await expect(rowOf(canvas, /Client: Seedbox East/).getByText(pendingHash)).toBeVisible()
    await userEvent.click(rowOf(canvas, /Client: Seedbox West/).getByRole('button', { name: 'Resolve removal' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Resolve missing download' }))
    for (const label of [/Release: Station\.S01E02E04\.WEB/, /Client: Seedbox West/, /Series: Station \(2021\)/, /Linked episodes: S01E02, S01E04/]) {
      await waitFor(() => expect(dialog.getByText(label)).toBeVisible())
    }
    await expect(dialog.queryByText(/Night Train/)).toBeNull()
    await expect(pending.resolveRemoval).not.toHaveBeenCalled()
    await userEvent.click(dialog.getByRole('button', { name: 'Release and blocklist' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(pending.resolveRemoval.mock.calls[0]?.[0]).toMatchObject({ blocklist: true, clientId: 7, issueId: 51, itemId: pendingHash })
    await waitFor(() => expect(canvas.queryByText(/Client: Seedbox West/)).toBeNull())
    await expect(canvas.getByText(/Client: Seedbox East/)).toBeVisible()
  }}
>
  <Issues activity={pending.activity} client={pending.client} />
</Story>

<Story
  name="Stale removal refreshes the list"
  asChild
  globals={desktop}
  beforeEach={() => pendingChanged.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const openWest = async () => {
      await canvas.findByText(/Client: Seedbox West/)
      await userEvent.click(rowOf(canvas, /Client: Seedbox West/).getByRole('button', { name: 'Resolve removal' }))
      return within(await canvas.findByRole('dialog', { name: 'Resolve missing download' }))
    }
    pendingChanged.resolveRemoval.mockRejectedValueOnce(new ConnectError('client temporarily offline', Code.Unavailable))
    pendingChanged.resolveRemoval.mockRejectedValueOnce(new ConnectError('download attribution changed', Code.FailedPrecondition))

    const dialog = await openWest()
    const release = dialog.getByRole('button', { name: 'Release without blocklist' })
    await userEvent.click(release)
    await expect(await dialog.findByRole('alert')).toHaveTextContent('client temporarily offline')
    await expect(release).toBeEnabled()
    await expect(pendingChanged.listIssues).toHaveBeenCalledTimes(1)

    pendingChanged.remove(pendingWest.id)
    pendingChanged.listIssues.mockResolvedValueOnce({ issues: [pendingReplacement, pendingEast] })
    await userEvent.click(release)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(await canvas.findByText(/Download activity changed/)).toBeVisible()
    await expect(await canvas.findByText(/Linked episodes: S02E01/)).toBeVisible()
    await expect(canvas.queryByText(/Linked episodes: S01E02/)).toBeNull()

    const refreshed = await openWest()
    await userEvent.click(refreshed.getByRole('button', { name: 'Release without blocklist' }))
    await waitFor(() => expect(pendingChanged.resolveRemoval).toHaveBeenCalledTimes(3))
    await expect(pendingChanged.resolveRemoval.mock.calls[2]?.[0]).toMatchObject({ blocklist: false, clientId: 7, issueId: 53, itemId: pendingHash })
  }}
>
  <Issues activity={pendingChanged.activity} client={pendingChanged.client} />
</Story>

<Story
  name="Confirm coverage of a movie"
  asChild
  globals={desktop}
  beforeEach={() => coverageMovie.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await openCoverage(canvas)
    const confirm = dialog.getByRole('button', { name: 'Confirm coverage' })
    await expect(confirm).toBeDisabled()
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Library title' }), 'Arrival (2016)')
    await expect(confirm).toBeEnabled()
    await userEvent.click(confirm)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(coverageMovie.confirmCoverage.mock.calls.map(([request]) => request)).toMatchObject([
      { clientId: 7, coverage: { media: { case: 'movieId', value: 97 } }, issueId: 61, itemId: ambiguousHash },
    ])
  }}
>
  <Issues activity={coverageMovie.activity} client={coverageMovie.client} files={coverageLibrary.client} />
</Story>

<Story
  name="Confirm exact episodes including an unselected season"
  asChild
  globals={desktop}
  beforeEach={() => coverageEpisodes.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await openCoverage(canvas)
    const confirm = dialog.getByRole('button', { name: 'Confirm coverage' })
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Media type' }), 'Series')
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Library title' }), 'Example show')
    await userEvent.click(await dialog.findByRole('checkbox', { name: /S02E01/ }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /S01E02/ }))
    await expect(confirm).toBeEnabled()
    await userEvent.click(dialog.getByRole('checkbox', { name: /S01E02/ }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /S02E01/ }))
    await expect(confirm).toBeDisabled()
    await userEvent.click(dialog.getByRole('checkbox', { name: /S01E02/ }))
    await userEvent.click(dialog.getByRole('checkbox', { name: /S02E01/ }))
    await userEvent.click(confirm)
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(coverageEpisodes.confirmCoverage.mock.calls.map(([request]) => request)).toMatchObject([
      { coverage: { media: { case: 'series', value: { episodeIds: [52, 61], seriesId: 42 } } }, issueId: 61 },
    ])
  }}
>
  <Issues activity={coverageEpisodes.activity} client={coverageEpisodes.client} files={coverageLibrary.client} />
</Story>

<Story
  name="Stale coverage confirmation refreshes the list"
  asChild
  globals={desktop}
  beforeEach={() => coverageStale.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const dialog = await openCoverage(canvas)
    coverageStale.confirmCoverage.mockRejectedValueOnce(new ConnectError('download attribution changed', Code.FailedPrecondition))
    coverageStale.remove(ambiguous.id)
    coverageStale.listIssues.mockResolvedValueOnce({ issues: [ambiguousReplacement] })
    await userEvent.selectOptions(dialog.getByRole('combobox', { name: 'Library title' }), 'Arrival (2016)')
    await userEvent.click(dialog.getByRole('button', { name: 'Confirm coverage' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(await canvas.findByText(/Download activity changed/)).toBeVisible()
    await expect(await canvas.findByText(/No unique match for Changed.Release/)).toBeVisible()
    await expect(canvas.queryByText(/No unique match for Arrival.2016/)).toBeNull()
  }}
>
  <Issues activity={coverageStale.activity} client={coverageStale.client} files={coverageLibrary.client} />
</Story>

<Story
  name="Note"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const note = within(canvas.getByText('Seedbox is unreachable: connection refused').closest('div') as HTMLElement)
    await expect(note.getByText('Its last known downloads stay dimmed.')).toBeVisible()
    await expect(note.getByRole('link', { name: 'Edit client' })).toHaveAttribute('href', '/settings/download-clients?edit=7')
    await expect(note.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#11')
  }}
>
  <IssueDisplay detail="Its last known downloads stay dimmed." issue={create(IssueSchema, { ...noteIssue, id: 11 })} />
</Story>

<Story
  name="Note on the screen of its fix"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText('Seedbox is unreachable: connection refused')).toBeVisible()
    await expect(canvas.queryByRole('link', { name: 'Edit client' })).toBeNull()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toBeVisible()
  }}
>
  <IssueDisplay here="/settings/download-clients" issue={noteIssue} />
</Story>

<Story
  name="Note of a dismissed issue"
  asChild
  tags={['!dev']}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(canvas.getByText(unknownText)).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#10')
    await expect(canvas.queryByText('Dismissed')).toBeNull()
  }}
>
  <IssueDisplay issue={dismissedNote} />
</Story>

<Story
  name="Telegram refusal"
  asChild
  tags={['!dev']}
  beforeEach={() => refusedEnglish.reset()}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('Telegram refused the message (HTTP 401): Unauthorized')
    const row = rowOf(canvas, 'Telegram refused the message (HTTP 401): Unauthorized')
    await expect(row.getByText(/^Telegram notifications · /)).toBeVisible()
  }}
>
  <Issues client={refusedEnglish.client} />
</Story>

<Story
  name="Telegram refusal in French"
  asChild
  tags={['!dev']}
  beforeEach={() => {
    refusedFrench.reset()
    void setLocale('fr', { reload: false })
    return () => {
      void setLocale('en', { reload: false })
    }
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await canvas.findByText('Telegram a refusé le message (HTTP 401) : Unauthorized')
    const row = rowOf(canvas, 'Telegram a refusé le message (HTTP 401) : Unauthorized')
    await expect(row.getByText(/^Notifications Telegram · /)).toBeVisible()
  }}
>
  <Issues client={refusedFrench.client} />
</Story>
