<script module lang="ts">
  import { create } from '@bufbuild/protobuf'
  import type { MessageInitShape } from '@bufbuild/protobuf'
  import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
  import { stubLibrary } from '@storybook-helpers/library-stub'
  import { desktop, phone, widthOf } from '@storybook-helpers/viewports'
  import { defineMeta } from '@storybook/sveltekit'
  import { expect, fn, userEvent, waitFor, within } from 'storybook/test'

  import Toaster from '@/components/ui/feedback/toast/toaster.svelte'
  import { DownloadActivityService } from '@/gen/armadarr/v1/download_activity_pb'
  import type { AssignImportFileRequest, DownloadLinkSchema, RetryImportRequest } from '@/gen/armadarr/v1/download_activity_pb'
  import {
    ConnectionStatus,
    DownloadClientService,
    DownloadItemSchema,
    DownloadQueueService,
    DownloadStatus,
    WatchQueueResponseSchema,
  } from '@/gen/armadarr/v1/download_clients_pb'
  import type { ClientQueue, DownloadClient } from '@/gen/armadarr/v1/download_clients_pb'
  import { IssueService, IssueSchema } from '@/gen/armadarr/v1/issues_pb'
  import type { Issue } from '@/gen/armadarr/v1/issues_pb'
  import { SeriesSchema } from '@/gen/armadarr/v1/library_pb'
  import type { Series } from '@/gen/armadarr/v1/library_pb'
  import { libraryClient } from '@/lib/client/api'

  import Downloads from './downloads.svelte'

  const { Story } = defineMeta({ component: Downloads, parameters: { layout: 'fullscreen' }, title: 'Features/Downloads' })

  const releaseTime = 1_781_524_800n

  interface ItemInit {
    addedAt?: bigint
    category?: string
    connectedLeechers?: bigint
    connectedSeeders?: bigint
    downloadSpeed?: bigint
    etaSeconds?: bigint
    leechers?: bigint
    link?: MessageInitShape<typeof DownloadLinkSchema>
    message?: string
    progress?: number
    seeders?: bigint
    status?: DownloadStatus
    uploadSpeed?: bigint
  }

  const item = (id: string, name: string, { addedAt = releaseTime, etaSeconds, ...init }: ItemInit = {}) =>
    create(DownloadItemSchema, {
      addedAt: { seconds: addedAt },
      category: 'tv',
      eta: etaSeconds === undefined ? undefined : { seconds: etaSeconds },
      id,
      name,
      progress: 0.5,
      sizeBytes: 3_200_000_000n,
      status: DownloadStatus.DOWNLOADING,
      ...init,
    })

  const client = (id: number, name: string, enabled = true): DownloadClient => ({
    $typeName: 'armadarr.v1.DownloadClient',
    enabled,
    id,
    isDefault: false,
    name,
    settings: {
      case: 'qbittorrent',
      value: { $typeName: 'armadarr.v1.QbittorrentSettings', hasPassword: false, url: 'http://localhost:8080', username: '' },
    },
  })

  const qbittorrent = client(7, 'qBittorrent')
  const seedbox = client(8, 'Seedbox')

  const downloadsOf = () => [
    item('a1', 'Dune.Part.Two.2024', {
      addedAt: releaseTime + 60n,
      connectedLeechers: 3n,
      connectedSeeders: 12n,
      downloadSpeed: 18_400_000n,
      etaSeconds: 3660n,
      leechers: 41n,
      progress: 0.62,
      seeders: 340n,
      uploadSpeed: 1_200_000n,
    }),
    item('a2', 'Severance.S02E07', { message: 'No space left on device', status: DownloadStatus.FAILED }),
  ]
  const seedboxDownloads = () => [item('b1', 'Perfect.Days.2023', { category: 'movies', status: DownloadStatus.PAUSED })]

  type WatchQueueEvent = MessageInitShape<typeof WatchQueueResponseSchema>['event']

  interface Scenario {
    clients?: DownloadClient[]
    /** Every action fails with this message. */
    failWith?: string
    issues?: Issue[]
    /** The queue stream fails at once. */
    streamDown?: boolean
    queues?: ScenarioQueue[]
  }

  interface ScenarioQueue {
    clientId: number
    items: ClientQueue['items']
    /** Defaults to the client's first session. */
    state?: { error?: string; sessionId?: string; status: ConnectionStatus }
  }

  /** The session ID a mocked client runs unless a scenario replaces it. */
  const sessionOf = (clientId: number, generation = 1) => `session-${clientId}-${generation}`

  const toSnapshot = (queued: ScenarioQueue[]) =>
    queued.map(({ state = { status: ConnectionStatus.CONNECTED }, ...queue }) => ({
      ...queue,
      state: { ...state, sessionId: state.sessionId ?? sessionOf(queue.clientId) },
    }))

  /** The generated services over a router transport, and what the actions were asked to do. */
  const scenario = ({
    clients: initialClients = [qbittorrent, seedbox],
    failWith,
    issues: initialIssues = [],
    queues,
    streamDown = false,
  }: Scenario = {}) => {
    let issues = initialIssues
    const calls = {
      add: [] as { category: string; clientId: number; magnet?: string; torrentBytes?: number }[],
      delete: [] as { clientId: number; deleteFiles: boolean; itemIds: string[]; sessionId: string }[],
      list: 0,
      pause: [] as { clientId: number; itemIds: string[] }[],
    }
    let clients = initialClients
    // Events the story sends after the snapshot.
    const outbox: WatchQueueEvent[] = []
    let wake: (() => void) | undefined = undefined
    const push = (event: WatchQueueEvent) => {
      outbox.push(event)
      wake?.()
    }
    const fail = () => {
      if (failWith !== undefined) {
        throw new ConnectError(failWith)
      }
    }
    let snapshot = toSnapshot(
      queues ?? [
        { clientId: qbittorrent.id, items: downloadsOf() },
        { clientId: seedbox.id, items: seedboxDownloads() },
      ]
    )
    /** The session each client runs now, which `DeleteDownloads` requires, as the real service does. */
    const running = () => new Map(snapshot.map((queue) => [queue.clientId, queue.state.sessionId]))
    return {
      calls,
      downloadClient: createClient(
        DownloadClientService,
        createRouterTransport(({ service }) => {
          service(DownloadClientService, {
            listClients: () => {
              calls.list += 1
              return { clients }
            },
          })
        })
      ),
      downloadQueue: createClient(
        DownloadQueueService,
        createRouterTransport(({ service }) => {
          service(DownloadQueueService, {
            addDownload: (request) => {
              fail()
              calls.add.push({
                category: request.category,
                clientId: request.clientId,
                magnet: request.source.case === 'magnetUri' ? request.source.value : undefined,
                torrentBytes: request.source.case === 'torrentFile' ? request.source.value.length : undefined,
              })
              return {}
            },
            deleteDownloads: (request) => {
              fail()
              if (request.sessionId === '') {
                throw new ConnectError('the session ID is missing', Code.InvalidArgument)
              }
              if (request.sessionId !== running().get(request.clientId)) {
                throw new ConnectError('the download client was restarted or reconfigured', Code.FailedPrecondition)
              }
              calls.delete.push({
                clientId: request.clientId,
                deleteFiles: request.deleteFiles,
                itemIds: request.itemIds,
                sessionId: request.sessionId,
              })
              return {}
            },
            listCategories: () => ({ categories: ['movies', 'tv'] }),
            pauseDownloads: (request) => {
              fail()
              calls.pause.push({ clientId: request.clientId, itemIds: request.itemIds })
              return {}
            },
            async *watchQueue(_request, context) {
              if (streamDown) {
                throw new ConnectError('stream down')
              }
              yield { event: { case: 'snapshot', value: { queues: snapshot } } }
              while (!context.signal.aborted) {
                for (const event of outbox.splice(0)) {
                  yield { event }
                }
                // eslint-disable-next-line no-await-in-loop -- the stream waits for the next event the story sends
                await new Promise<void>((resolve) => {
                  wake = resolve
                  context.signal.addEventListener('abort', () => resolve(), { once: true })
                })
              }
            },
          })
        })
      ),
      issues: createClient(
        IssueService,
        createRouterTransport(({ service }) => {
          service(IssueService, {
            listIssues: ({ includeDismissed }) => ({ issues: includeDismissed ? issues : issues.filter((issue) => !issue.dismissedAt) }),
          })
        })
      ),
      push,
      /** A client list change made elsewhere, which the page learns only by asking again. */
      setClients: (next: DownloadClient[]) => {
        clients = next
      },
      setIssues: (next: Issue[]) => {
        issues = next
      },
      /** What the next stream starts from, after a replacement session: send `resync` to make the page read it. */
      setSnapshot: (next: ScenarioQueue[]) => {
        snapshot = toSnapshot(next)
      },
    }
  }

  const overview = scenario()
  const seriesId = 19
  const linkedPack = (episodeIds: number[], imported = false) =>
    item('pack', 'Example.Show.S01', { link: { coverage: { media: { case: 'series', value: { episodeIds, seriesId } } }, imported } })
  const linkedQueue = scenario({ clients: [qbittorrent], queues: [{ clientId: qbittorrent.id, items: [linkedPack([15, 16])] }] })
  const linkedCatalog = stubLibrary({
    series: [
      {
        seasons: [
          {
            episodes: [
              { id: 15, number: 1 },
              { id: 16, number: 2 },
            ],
            number: 1,
          },
        ],
        summary: { id: seriesId, title: 'Example Show' },
      },
    ],
  })
  const unreachable = scenario({
    issues: [
      create(IssueSchema, {
        dismissedAt: { seconds: releaseTime },
        id: 7,
        params: { error: 'stored credentials cannot be decrypted, enter them again', name: 'Seedbox' },
        reason: 'client_misconfigured',
        scope: String(seedbox.id),
        source: 'downloads.poller',
        subject: String(seedbox.id),
      }),
    ],
    queues: [
      { clientId: qbittorrent.id, items: downloadsOf() },
      {
        clientId: seedbox.id,
        items: seedboxDownloads(),
        state: { error: 'stream-only connection detail', status: ConnectionStatus.UNREACHABLE },
      },
    ],
  })
  const importItemId = 'Box:A/part?x&y'
  const importScope = `8/${importItemId}`
  const blockedImport = scenario({
    issues: [
      create(IssueSchema, {
        id: 93,
        reason: 'not_an_upgrade',
        scope: importScope,
        source: 'downloads.import',
        subject: 'pack/episode.mkv',
      }),
    ],
    queues: [
      { clientId: qbittorrent.id, items: [item(importItemId, 'Same hash on qBittorrent')] },
      { clientId: seedbox.id, items: [item(importItemId, 'Blocked import on Seedbox')] },
    ],
  })
  const ambiguousFile = create(IssueSchema, {
    id: 94,
    reason: 'ambiguous',
    scope: '7/pack',
    source: 'downloads.import',
    subject: 'pack/episode.mkv',
  })
  const failedFile = create(IssueSchema, { ...ambiguousFile, id: 95, params: { error: 'Invalid video data' }, reason: 'transcode_failed' })
  const replacementFile = create(IssueSchema, {
    ...ambiguousFile,
    id: 96,
    reason: 'unmatched_file',
  })
  const importWith = (issue: Issue) => scenario({ clients: [qbittorrent], issues: [issue], queues: [{ clientId: 7, items: [linkedPack([15])] }] })
  const assignment = importWith(ambiguousFile)
  const retry = importWith(failedFile)
  const assignImportFile = fn((request: AssignImportFileRequest) => {
    if (request.issueId === 94) {
      throw new ConnectError('the previous issue no longer exists', Code.FailedPrecondition)
    }
    assignment.setIssues([])
    return {}
  })
  const retryImport = fn((_request: RetryImportRequest) => ({}))
  const importActivity = createClient(
    DownloadActivityService,
    createRouterTransport(({ service }) => service(DownloadActivityService, { assignImportFile, retryImport }))
  )
  const selecting = scenario()
  const adding = scenario()
  const failing = scenario({ failWith: 'client down' })
  const noClient = scenario({ clients: [] })
  const nothingEnabled = scenario({ clients: [client(7, 'qBittorrent', false)], queues: [] })
  const empty = scenario({ clients: [qbittorrent], queues: [{ clientId: qbittorrent.id, items: [] }] })
  const stacked = scenario()
  const streamDown = scenario({ clients: [], streamDown: true })
  const becomingUnreachable = scenario()
  const elsewhere = scenario()
  const replaced = scenario()
  const oneDisabled = scenario({
    clients: [qbittorrent, client(8, 'Seedbox', false)],
    queues: [{ clientId: qbittorrent.id, items: downloadsOf() }],
  })
</script>

{#snippet page(harness: ReturnType<typeof scenario>)}
  <div class="frame">
    <Downloads downloadClient={harness.downloadClient} downloadQueue={harness.downloadQueue} issues={harness.issues} />
  </div>
  <Toaster />
{/snippet}

<Story name="Overview" asChild globals={desktop}>
  {@render page(overview)}
</Story>

<Story name="Unreachable client" asChild globals={desktop}>
  {@render page(unreachable)}
</Story>

<Story
  name="Open import issue download"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const target = within(await canvas.findByRole('row', { name: /Blocked import on Seedbox/ }))
    const other = within(canvas.getByRole('row', { name: /Same hash on qBittorrent/ }))
    const marked = target.getByText('Blocked import on Seedbox').parentElement
    await expect(marked).toHaveAttribute('aria-current', 'location')
    await expect(marked).toHaveFocus()
    await expect(other.getByText('Same hash on qBittorrent').parentElement).not.toHaveAttribute('aria-current')
    await expect(await target.findByText('The release does not improve the current library file.')).toBeVisible()
    await expect(other.queryByRole('button', { name: 'Remove' })).toBeNull()
    await userEvent.click(target.getByRole('button', { name: 'Remove' }))
    const dialog = within(await canvas.findByRole('dialog'))
    await userEvent.click(dialog.getByRole('button', { name: 'Delete torrent and files' }))
    await waitFor(() =>
      expect(blockedImport.calls.delete).toEqual([{ clientId: 8, deleteFiles: true, itemIds: [importItemId], sessionId: sessionOf(8) }])
    )
  }}
>
  <Downloads
    downloadClient={blockedImport.downloadClient}
    downloadQueue={blockedImport.downloadQueue}
    issues={blockedImport.issues}
    target={importScope}
  />
</Story>

<Story
  name="Assign an episode from the linked series"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    assignment.setIssues([ambiguousFile])
    assignImportFile.mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const chooseEpisode = async () => {
      await userEvent.click(await canvas.findByRole('button', { name: 'Assign' }))
      const dialog = within(await canvas.findByRole('dialog', { name: 'Assign import file' }))
      await waitFor(() => expect(dialog.getByText('pack/episode.mkv', { exact: true })).toBeVisible())
      const episode = await dialog.findByRole('combobox', { name: 'Episode' })
      // The linked season's second episode was not in the predicted or effective coverage.
      await userEvent.selectOptions(episode, '16')
      return dialog.getByRole('button', { name: 'Assign' })
    }
    const first = await chooseEpisode()
    assignment.setIssues([replacementFile])
    assignment.push({
      case: 'clientStateChanged',
      value: { clientId: 7, state: { sessionId: sessionOf(7, 2), status: ConnectionStatus.CONNECTED } },
    })
    await canvas.findByText('The file could not be matched to the linked title.')
    await userEvent.click(first)
    await expect(await canvas.findByText(/Your choice was not applied/)).toBeVisible()
    await userEvent.click(await chooseEpisode())
    await waitFor(() => expect(assignImportFile).toHaveBeenCalledTimes(2))
    for (const [index, issueId] of [94, 96].entries()) {
      await expect(assignImportFile.mock.calls[index]?.[0]).toMatchObject({
        clientId: 7,
        file: 'pack/episode.mkv',
        issueId,
        itemId: 'pack',
        target: { case: 'episodeId', value: 16 },
      })
    }
  }}
>
  <Downloads
    activity={importActivity}
    downloadClient={assignment.downloadClient}
    downloadQueue={assignment.downloadQueue}
    issues={assignment.issues}
    library={linkedCatalog.client}
  />
</Story>

<Story
  name="Retry the exact failed import"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    retryImport.mockClear()
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Retry' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Retry import' }))
    await waitFor(() => expect(dialog.getByText('pack/episode.mkv', { exact: true })).toBeVisible())
    await userEvent.click(dialog.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(retryImport).toHaveBeenCalledTimes(1))
    await expect(retryImport.mock.calls[0]?.[0]).toMatchObject({ clientId: 7, issueId: 95, itemId: 'pack' })
    await expect(await canvas.findByText('Could not prepare and validate the video for import: Invalid video data')).toBeVisible()
  }}
>
  <Downloads
    activity={importActivity}
    downloadClient={retry.downloadClient}
    downloadQueue={retry.downloadQueue}
    issues={retry.issues}
    library={linkedCatalog.client}
  />
</Story>

<Story name="Without a client" asChild globals={desktop}>
  {@render page(noClient)}
</Story>

<Story
  name="Table"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const table = within(await canvas.findByRole('table', { name: 'Downloads' }))
    await waitFor(() => expect(table.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' })).toBeVisible())
    await expect(window.innerWidth).toBe(widthOf('desktop'))
    await expect(table.getAllByRole('columnheader').map((header) => header.textContent?.trim())).toEqual([
      'Select all',
      'Name',
      'Client',
      'Progress',
      'Status',
      'Size',
      'Peers',
      'Speed',
      'ETA',
    ])
    const dune = within(table.getByRole('row', { name: /Dune\.Part\.Two/ }))
    await expect(dune.getByRole('progressbar', { name: 'Dune.Part.Two.2024 progress' })).toHaveAttribute('aria-valuenow', '62')
    await expect(dune.getByText('Downloading')).toBeVisible()
    await expect(dune.getByText('3.2 GB')).toBeVisible()
    await expect(dune.getByRole('img', { name: 'Seeders, connected (swarm): 12 (340)' })).toHaveTextContent('↑ 12 (340)')
    await expect(dune.getByRole('img', { name: 'Leechers, connected (swarm): 3 (41)' })).toHaveTextContent('↓ 3 (41)')
    await expect(dune.getByRole('img', { name: 'Download: 18 MB/s' })).toHaveTextContent('↓ 18 MB/s')
    await expect(dune.getByRole('img', { name: 'Upload: 1.2 MB/s' })).toHaveTextContent('↑ 1.2 MB/s')
    await expect(dune.getByText('1 h 1 min')).toBeVisible()
    await expect(dune.getByText('tv')).toBeVisible()
    await expect(dune.getByText('qBittorrent')).toBeVisible()
    const failed = within(table.getByRole('row', { name: /Severance/ }))
    await expect(failed.getByText('No space left on device')).toBeVisible()
    await expect(failed.getByText('tv')).toBeVisible()
    const client = within(canvas.getByRole('list', { name: 'Download clients' }))
    await expect(client.getAllByRole('listitem').map((chip) => chip.textContent?.replaceAll(/\s+/g, ' ').trim())).toEqual([
      'qBittorrent Connected',
      'Seedbox Connected',
    ])
  }}
>
  {@render page(overview)}
</Story>

<Story
  name="Refresh episode codes when the same linked download changes coverage"
  asChild
  tags={['!dev']}
  globals={desktop}
  beforeEach={() => {
    linkedCatalog.reset()
    const getSeries = libraryClient.getSeries
    libraryClient.getSeries = linkedCatalog.client.getSeries
    return () => {
      libraryClient.getSeries = getSeries
    }
  }}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const row = within(await canvas.findByRole('row', { name: /Example\.Show\.S01/ }))
    await expect(await row.findByRole('link', { name: 'Example Show' })).toHaveAttribute('href', `/series/${seriesId}`)
    await expect(await row.findByText('S01E01, S01E02')).toBeVisible()
    // The tracked title replaces the torrent name, which stays one press away.
    await expect(row.getByText('Example.Show.S01')).not.toBeVisible()
    await userEvent.click(row.getByRole('button', { name: 'Torrent name' }))
    await expect(row.getByRole('tooltip')).toHaveTextContent('Example.Show.S01')
    await expect(row.getByText('Example.Show.S01')).toBeVisible()
    await expect(row.getByRole('checkbox')).not.toBeChecked()
    await userEvent.keyboard('{Escape}')

    // Metadata renumbered a retained episode and added another. Hold the catalog response
    // while the queue already shows the new automatic coverage for the same torrent.
    const answer = Promise.withResolvers<{ series: Series }>()
    linkedCatalog.getSeries.mockImplementationOnce(() => answer.promise)
    linkedQueue.push({
      case: 'itemsChanged',
      value: { clientId: qbittorrent.id, removed: [], upserted: [{ ...linkedPack([15, 17]), progress: 0.75 }] },
    })
    await waitFor(() => expect(row.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '75'))
    await expect(row.queryByText(/S01E0[12]/)).toBeNull()
    answer.resolve({
      series: create(SeriesSchema, {
        seasons: [
          {
            episodes: [
              { id: 15, number: 2 },
              { id: 17, number: 3 },
            ],
            number: 1,
          },
        ],
        summary: { id: seriesId, title: 'Example Show' },
      }),
    })
    await expect(await row.findByText('S01E02, S01E03')).toBeVisible()
    linkedQueue.push({ case: 'itemsChanged', value: { clientId: qbittorrent.id, removed: [], upserted: [linkedPack([15, 17], true)] } })
    await expect(await row.findByText('Imported')).toBeVisible()
    await expect(row.getByText('S01E02, S01E03')).toBeVisible()
  }}
>
  {@render page(linkedQueue)}
</Story>

<Story
  name="Unreachable client banner"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const banner = await canvas.findByRole('status')
    await expect(banner).toHaveTextContent('Seedbox is misconfigured: stored credentials cannot be decrypted, enter them again')
    await expect(canvas.queryByText('stream-only connection detail', { exact: false })).toBeNull()
    await expect(within(banner).getByRole('link', { name: 'Edit client' })).toHaveAttribute('href', '/settings/download-clients?edit=8')
    await expect(within(banner).getByRole('link', { name: 'View issue' })).toHaveAttribute('href', '/issues#7')
    const stale = await canvas.findByRole('checkbox', { name: 'Select Perfect.Days.2023' })
    await expect(stale).toBeDisabled()
    await expect(canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' })).toBeEnabled()
    await expect(canvas.getByText('Last known state')).toBeVisible()
  }}
>
  {@render page(unreachable)}
</Story>

<Story
  name="Pause and delete"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('checkbox', { name: 'Select all' }))
    const bar = within(await canvas.findByRole('toolbar', { name: 'Selected downloads' }))
    await waitFor(() => expect(bar.getByText('3 selected')).toBeVisible())

    await userEvent.click(bar.getByRole('button', { name: 'Pause' }))
    await waitFor(() => expect(selecting.calls.pause).toHaveLength(2))
    await expect(
      selecting.calls.pause.map((call) => ({ ...call, itemIds: call.itemIds.toSorted() })).toSorted((a, b) => a.clientId - b.clientId)
    ).toEqual([
      { clientId: 7, itemIds: ['a1', 'a2'] },
      { clientId: 8, itemIds: ['b1'] },
    ])
    await waitFor(() => expect(canvas.queryByRole('toolbar', { name: 'Selected downloads' })).toBeNull())

    await userEvent.click(canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' }))
    await userEvent.click(canvas.getByRole('checkbox', { name: 'Select Perfect.Days.2023' }))
    await userEvent.click(bar.getByRole('button', { name: 'Delete' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete 2 torrents and their files?' }))
    await waitFor(() => expect(dialog.getByText(/downloaded files will be permanently deleted from disk/i)).toBeVisible())
    await expect(dialog.queryByRole('checkbox')).toBeNull()
    await expect(selecting.calls.delete).toEqual([])
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await expect(selecting.calls.delete).toEqual([])

    await userEvent.click(bar.getByRole('button', { name: 'Delete' }))
    const again = within(await canvas.findByRole('dialog', { name: 'Delete 2 torrents and their files?' }))
    await userEvent.click(again.getByRole('button', { name: 'Delete torrents and files' }))
    await waitFor(() =>
      expect(selecting.calls.delete.toSorted((a, b) => a.clientId - b.clientId)).toEqual([
        { clientId: 7, deleteFiles: true, itemIds: ['a1'], sessionId: 'session-7-1' },
        { clientId: 8, deleteFiles: true, itemIds: ['b1'], sessionId: 'session-8-1' },
      ])
    )
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
  }}
>
  {@render page(selecting)}
</Story>

<Story
  name="Client becomes unreachable"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('checkbox', { name: 'Select Dune.Part.Two.2024' }))
    await userEvent.click(canvas.getByRole('checkbox', { name: 'Select Perfect.Days.2023' }))
    const bar = within(await canvas.findByRole('toolbar', { name: 'Selected downloads' }))
    await waitFor(() => expect(bar.getByText('2 selected')).toBeVisible())

    becomingUnreachable.push({
      case: 'clientStateChanged',
      value: { clientId: 8, state: { error: 'connection refused', status: ConnectionStatus.UNREACHABLE } },
    })
    await waitFor(() => expect(bar.getByText('1 selected')).toBeVisible())
    await userEvent.click(bar.getByRole('button', { name: 'Pause' }))
    await waitFor(() => expect(becomingUnreachable.calls.pause).toEqual([{ clientId: 7, itemIds: ['a1'] }]))
  }}
>
  {@render page(becomingUnreachable)}
</Story>

<Story
  name="Client changed elsewhere"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const addButton = () => canvas.getByRole('button', { name: 'Add torrent' })
    await expect(await canvas.findByRole('checkbox', { name: 'Select Perfect.Days.2023' })).toBeVisible()
    await expect(elsewhere.calls.list).toBe(1)

    // Another client disables Seedbox: the queue drops it and the page reads the list again.
    elsewhere.setClients([qbittorrent, client(8, 'Seedbox', false)])
    elsewhere.push({ case: 'clientRemoved', value: { clientId: 8 } })
    await waitFor(() => expect(canvas.queryByRole('checkbox', { name: 'Select Perfect.Days.2023' })).toBeNull())
    await waitFor(() => expect(canvas.getByRole('list', { name: 'Download clients' }).children).toHaveLength(1))
    await expect(addButton()).toBeEnabled()

    // It enables Seedbox again, a client the page already knows.
    elsewhere.setClients([qbittorrent, seedbox])
    elsewhere.push({
      case: 'clientStateChanged',
      value: { clientId: 8, state: { sessionId: sessionOf(8, 2), status: ConnectionStatus.CONNECTED } },
    })
    elsewhere.push({ case: 'itemsChanged', value: { clientId: 8, removed: [], upserted: seedboxDownloads() } })
    await expect(await canvas.findByRole('checkbox', { name: 'Select Perfect.Days.2023' })).toBeVisible()
    await waitFor(() => expect(canvas.getByRole('list', { name: 'Download clients' }).children).toHaveLength(2))

    // An item event does not read the list.
    const reads = elsewhere.calls.list
    elsewhere.push({ case: 'itemsChanged', value: { clientId: 7, removed: [], upserted: [item('a3', 'Andor.S02E01')] } })
    await expect(await canvas.findByRole('checkbox', { name: 'Select Andor.S02E01' })).toBeVisible()
    await expect(elsewhere.calls.list).toBe(reads)

    // It deletes Seedbox: the table stays, for the one client left.
    elsewhere.setClients([qbittorrent])
    elsewhere.push({ case: 'clientRemoved', value: { clientId: 8 } })
    await waitFor(() => expect(canvas.queryByRole('checkbox', { name: 'Select Perfect.Days.2023' })).toBeNull())
    await expect(canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' })).toBeVisible()

    // It deletes the last client: the no-client state replaces the table, and Add is disabled.
    elsewhere.setClients([])
    elsewhere.push({ case: 'clientRemoved', value: { clientId: 7 } })
    await expect(await canvas.findByRole('heading', { name: 'No download client' })).toBeVisible()
    await expect(canvas.queryByRole('table')).toBeNull()
    await expect(addButton()).toBeDisabled()

    // It adds a client with nothing to download: the empty table state, and Add is available.
    elsewhere.setClients([qbittorrent])
    elsewhere.push({
      case: 'clientStateChanged',
      value: { clientId: 7, state: { sessionId: sessionOf(7, 3), status: ConnectionStatus.CONNECTED } },
    })
    await expect(await canvas.findByRole('heading', { name: 'No downloads' })).toBeVisible()
    await expect(addButton()).toBeEnabled()
  }}
>
  {@render page(elsewhere)}
</Story>

<Story
  name="Stale delete confirmation"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('checkbox', { name: 'Select Dune.Part.Two.2024' }))
    await userEvent.click(within(canvas.getByRole('toolbar', { name: 'Selected downloads' })).getByRole('button', { name: 'Delete' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete 1 torrent and its files?' }))
    const confirm = dialog.getByRole('button', { name: 'Delete torrent and files' })
    await expect(confirm).toBeEnabled()

    // Qbittorrent runs a new session, on another host, which has a torrent with the same item ID.
    replaced.setSnapshot([
      {
        clientId: 7,
        items: [item('a1', 'Dune.Part.Two.2024 (other host)')],
        state: { sessionId: sessionOf(7, 2), status: ConnectionStatus.CONNECTED },
      },
      { clientId: 8, items: seedboxDownloads() },
    ])
    replaced.push({ case: 'resync', value: {} })
    await expect(await dialog.findByRole('alert')).toHaveTextContent('qBittorrent was restarted or reconfigured.')
    await expect(confirm).toBeDisabled()
    // The torrent is still selected and listed, under the same ID.
    await expect(canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024 (other host)' })).toBeChecked()
    await userEvent.click(confirm)
    await expect(replaced.calls.delete).toEqual([])

    // A new confirmation carries the new session.
    await userEvent.click(dialog.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
    await userEvent.click(within(canvas.getByRole('toolbar', { name: 'Selected downloads' })).getByRole('button', { name: 'Delete' }))
    const again = within(await canvas.findByRole('dialog', { name: 'Delete 1 torrent and its files?' }))
    await userEvent.click(again.getByRole('button', { name: 'Delete torrent and files' }))
    await waitFor(() => expect(replaced.calls.delete).toEqual([{ clientId: 7, deleteFiles: true, itemIds: ['a1'], sessionId: 'session-7-2' }]))
  }}
>
  {@render page(replaced)}
</Story>

<Story
  name="Failed action"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('checkbox', { name: 'Select Dune.Part.Two.2024' }))
    const bar = within(canvas.getByRole('toolbar', { name: 'Selected downloads' }))
    await userEvent.click(bar.getByRole('button', { name: 'Pause' }))
    await waitFor(async () => expect(await canvas.findByText('Something went wrong. client down')).toBeVisible())
    await waitFor(() => expect(bar.getByText('1 selected')).toBeVisible())
    await expect(canvas.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' })).toBeChecked()

    await userEvent.click(bar.getByRole('button', { name: 'Delete' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Delete 1 torrent and its files?' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Delete torrent and files' }))
    await expect(await dialog.findByRole('alert')).toHaveTextContent('client down')
    await waitFor(() => expect(canvas.getByRole('dialog', { name: 'Delete 1 torrent and its files?' })).toBeVisible())
    await waitFor(() => expect(bar.getByText('1 selected')).toBeVisible())
  }}
>
  {@render page(failing)}
</Story>

<Story
  name="Add torrent"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Add torrent' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Add torrent' }))
    const add = dialog.getByRole('button', { name: 'Add' })
    await expect(add).toBeDisabled()

    await userEvent.type(dialog.getByRole('textbox', { name: 'Magnet link' }), 'https://example.org/x.torrent')
    await expect(dialog.getByText(/HTTP links aren't accepted\. Download/)).toBeVisible()
    await expect(add).toBeDisabled()

    await userEvent.clear(dialog.getByRole('textbox', { name: 'Magnet link' }))
    await userEvent.type(dialog.getByRole('textbox', { name: 'Magnet link' }), 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567')
    await userEvent.selectOptions(dialog.getByLabelText('Client'), 'Seedbox')
    await dialog.findByRole('option', { name: 'tv' })
    await userEvent.selectOptions(dialog.getByLabelText('Category'), 'tv')
    await userEvent.click(add)
    await waitFor(() =>
      expect(adding.calls.add).toEqual([{ category: 'tv', clientId: 8, magnet: 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567' }])
    )
    await waitFor(() => expect(canvas.queryByRole('dialog')).toBeNull())
  }}
>
  {@render page(adding)}
</Story>

<Story
  name="Add torrent file"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await userEvent.click(await canvas.findByRole('button', { name: 'Add torrent' }))
    const dialog = within(await canvas.findByRole('dialog', { name: 'Add torrent' }))
    await userEvent.click(dialog.getByRole('button', { name: 'Torrent file' }))
    const input = canvasElement.querySelector<HTMLInputElement>('input[type="file"]')
    if (input === null) {
      throw new Error('the file picker is missing')
    }

    const tooBig = new File([new Uint8Array(8 * 1024 * 1024 + 1)], 'big.torrent')
    await userEvent.upload(input, tooBig, { applyAccept: false })
    await expect(dialog.getByRole('alert')).toHaveTextContent('big.torrent is 8 MiB, above the 8 MiB limit.')
    await expect(dialog.getByRole('button', { name: 'Add' })).toBeDisabled()

    await userEvent.upload(input, new File([new Uint8Array(12)], 'small.torrent'), { applyAccept: false })
    await userEvent.click(dialog.getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(adding.calls.add.at(-1)).toEqual({ category: '', clientId: 7, torrentBytes: 12 }))
  }}
>
  {@render page(adding)}
</Story>

<Story
  name="No client"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('link', { name: 'Open settings' })).toHaveAttribute('href', '/settings/download-clients')
    await expect(canvas.getByRole('heading', { name: 'No download client' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Add torrent' })).toBeDisabled()
    await expect(canvas.queryByRole('table')).toBeNull()
  }}
>
  {@render page(noClient)}
</Story>

<Story
  name="Queue stream down"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'No download client' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Open settings' })).toHaveAttribute('href', '/settings/download-clients')
    await expect(canvas.getByRole('button', { name: 'Add torrent' })).toBeDisabled()
  }}
>
  {@render page(streamDown)}
</Story>

<Story
  name="Disabled client"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('columnheader', { name: 'Client' })).toBeVisible()
    await expect(canvas.getByRole('list', { name: 'Download clients' }).children).toHaveLength(1)
    await expect(canvas.queryByText('Seedbox')).toBeNull()
  }}
>
  {@render page(oneDisabled)}
</Story>

<Story
  name="No enabled client"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'No enabled download client' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Open settings' })).toHaveAttribute('href', '/settings/download-clients')
    await expect(canvas.getByRole('button', { name: 'Add torrent' })).toBeDisabled()
  }}
>
  {@render page(nothingEnabled)}
</Story>

<Story
  name="No downloads"
  asChild
  tags={['!dev']}
  globals={desktop}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    await expect(await canvas.findByRole('heading', { name: 'No downloads' })).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Add torrent' })).toBeEnabled()
    await expect(canvas.queryByRole('columnheader', { name: 'Client' })).toBeNull()
  }}
>
  {@render page(empty)}
</Story>

<Story
  name="Phone rows"
  asChild
  tags={['!dev']}
  globals={phone}
  play={async ({ canvasElement }) => {
    const canvas = within(canvasElement)
    const table = within(await canvas.findByRole('table', { name: 'Downloads' }))
    const row = within(await table.findByRole('row', { name: /Dune\.Part\.Two/ }))
    await expect(window.innerWidth).toBe(widthOf('phone'))
    await expect(table.getByText('Select all')).toBeVisible()
    await expect(table.queryByRole('columnheader', { name: 'Name' })).toBeNull()
    await expect(getComputedStyle(row.getByText('1 h 1 min'), '::before').content).toContain('ETA')
    await expect(row.getByText('↑ 12 (340)')).toBeVisible()
    await expect(row.getByText('↓ 3 (41)')).toBeVisible()
    await expect(row.getByRole('img', { name: 'Download: 18 MB/s' })).toBeVisible()
    await expect(row.getByRole('progressbar')).toBeVisible()

    // An untracked paused torrent has no tracked title, peers, speed or estimate, so those cells take no room:
    // only the checkbox, name, client, progress, status and size cells are left.
    const paused = within(table.getByRole('row', { name: /Perfect\.Days/ }))
    await expect(paused.getAllByRole('cell')).toHaveLength(6)

    await userEvent.click(row.getByRole('checkbox', { name: 'Select Dune.Part.Two.2024' }))
    const bar = canvas.getByRole('toolbar', { name: 'Selected downloads' })
    await waitFor(() => expect(within(bar).getByRole('button', { name: 'Clear' })).toBeVisible())
    await userEvent.click(within(bar).getByRole('button', { name: 'Clear' }))
    await waitFor(() => expect(canvas.queryByRole('toolbar', { name: 'Selected downloads' })).toBeNull())
  }}
>
  {@render page(stacked)}
</Story>

<style>
  .frame {
    padding: var(--s-6) var(--gutter);
  }
</style>
