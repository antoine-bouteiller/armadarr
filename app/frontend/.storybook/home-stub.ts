import type { MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'

import { ConnectionStatus, DownloadQueueService, DownloadStatus } from '@/gen/armadarr/v1/download_clients_pb'
import type { WatchQueueResponseSchema } from '@/gen/armadarr/v1/download_clients_pb'
import { IssueService } from '@/gen/armadarr/v1/issues_pb'
import { LibraryMediaKind, LibraryService } from '@/gen/armadarr/v1/library_pb'
import { RequestAdminService, RequestStatus } from '@/gen/armadarr/v1/requests_pb'
import { SystemService } from '@/gen/armadarr/v1/system_pb'

const ago = (minutes: number) => timestampFromMs(Date.now() - minutes * 60_000)

const stopped = (signal: AbortSignal) =>
  signal.aborted ? Promise.resolve() : new Promise<void>((resolve) => signal.addEventListener('abort', () => resolve(), { once: true }))

const unavailable = () => {
  throw new ConnectError('Database is offline', Code.Unavailable)
}
const unavailableTransport = createRouterTransport(({ service }) => {
  service(IssueService, { listIssues: unavailable })
  service(RequestAdminService, { listRequests: unavailable })
  service(LibraryService, { getLibraryOverview: unavailable })
})
export const unreadable = {
  issues: createClient(IssueService, unavailableTransport),
  library: createClient(LibraryService, unavailableTransport),
  requests: createClient(RequestAdminService, unavailableTransport),
}

export const recoveringSystem = () => {
  let attempts = 0
  const client = createClient(
    SystemService,
    createRouterTransport(({ service }) => {
      service(SystemService, {
        async *watchSystemStatus(_request, { signal }) {
          attempts++
          if (attempts === 1) {
            throw new ConnectError('monitor offline', Code.Unavailable)
          }
          if (attempts === 2) {
            return
          }
          yield { status: { cpuUsage: 0.32 } }
          await stopped(signal)
        },
      })
    })
  )
  return {
    client,
    reset: () => {
      attempts = 0
    },
  }
}

const torrent = (id: number, status = DownloadStatus.DOWNLOADING) => ({
  addedAt: ago(6 - id),
  id: String(id),
  name: `Torrent ${id}`,
  progress: id / 10,
  status,
})

export const homeStub = ({
  empty = false,
  holdStatus = false,
  secondClient = false,
  history = Array.from({ length: 60 }, (_unused, index) => BigInt(Math.round(3_000_000 + 850_000 * Math.sin(index / 4) + 300_000 * Math.sin(index)))),
} = {}) => {
  type Event = MessageInitShape<typeof WatchQueueResponseSchema>['event']
  const events: Event[] = []
  let wake: (() => void) | undefined = undefined
  const publish = (event: Event) => {
    events.push(event)
    wake?.()
  }
  let sample = new AbortController()
  const advance = () => {
    sample.abort()
    sample = new AbortController()
  }
  const transport = createRouterTransport(({ service }) => {
    service(IssueService, {
      listIssues: () => ({
        issues: empty
          ? []
          : [5, 2, 6, 1, 4, 3].map((id) => ({
              dismissedAt: id === 6 ? ago(0) : undefined,
              firstSeenAt: ago(6 - id),
              id,
              params: { error: 'Permission denied' },
              reason: 'root_folder_unreadable',
              source: 'library.scan',
              subject: `Folder ${id}`,
            })),
      }),
    })
    service(RequestAdminService, {
      listRequests: () => ({
        requests: empty
          ? []
          : ['Fourth', 'Decided', 'First', 'Third', 'Second'].map((name, index) => ({
              request: {
                name,
                requestedAt: ago([10, 6000, 2880, 120, 150][index]),
                status: name === 'Decided' ? RequestStatus.APPROVED : RequestStatus.PENDING,
              },
            })),
      }),
    })
    service(LibraryService, {
      getLibraryOverview: () =>
        empty
          ? {}
          : {
              episodeCount: 3,
              movieCount: 2,
              recentlyAdded: [
                { addedAt: ago(120), id: 1, kind: LibraryMediaKind.SERIES, title: 'Severance', tmdbId: 101, year: 2022 },
                { addedAt: ago(1440), id: 2, kind: LibraryMediaKind.MOVIE, title: 'Past Lives', tmdbId: 202, year: 2023 },
                { addedAt: ago(4320), id: 1, kind: LibraryMediaKind.MOVIE, title: 'Aftersun', tmdbId: 199, year: 2022 },
              ],
              seriesCount: 1,
            },
    })
    service(SystemService, {
      async *watchSystemStatus(_request, { signal }) {
        if (holdStatus) {
          await stopped(AbortSignal.any([signal, sample.signal]))
        }
        const next = AbortSignal.any([signal, sample.signal])
        const filesystems = [50, 92, 96].map((percent) => ({
          availableBytes: BigInt(100 - percent),
          mountPoint: `/disk-${percent}`,
          sizeBytes: 120n,
          usedBytes: BigInt(percent),
        }))
        const host = holdStatus ? {} : { cpuCores: 4, cpuUsage: 0.18, memoryTotalBytes: 16_000_000_000n, memoryUsedBytes: 5_200_000_000n }
        yield { status: { ...host, filesystems: [...filesystems, { mountPoint: '/offline', unavailable: true }] } }
        await stopped(next)
        if (!signal.aborted) {
          yield {
            status: {
              cpuCores: 4,
              cpuUsage: 0.85,
              filesystems: [{ availableBytes: 40n, mountPoint: '/offline', sizeBytes: 100n, usedBytes: 60n }],
              memoryTotalBytes: 100n,
              memoryUsedBytes: 95n,
            },
          }
        }
        await stopped(signal)
      },
    })
    service(DownloadQueueService, {
      async *watchQueue(_request, { signal }) {
        signal.addEventListener('abort', () => wake?.(), { once: true })
        const items = [
          torrent(1),
          torrent(5),
          torrent(2),
          torrent(4, DownloadStatus.CHECKING),
          torrent(3, DownloadStatus.QUEUED),
          { id: 'shogun', name: 'Shogun', progress: 0.4, status: DownloadStatus.STALLED },
          { id: 'holdovers', message: 'No space left', name: 'Holdovers', status: DownloadStatus.FAILED },
        ]
        const queues = empty ? [] : [{ clientId: 1, items, state: { status: ConnectionStatus.CONNECTED } }]
        if (secondClient) {
          queues.push({
            clientId: 2,
            items: [
              { ...torrent(5), name: 'Remote torrent' },
              { id: 'holdovers', message: 'Read only', name: 'Remote Holdovers', status: DownloadStatus.FAILED },
            ],
            state: { status: ConnectionStatus.CONNECTED },
          })
        }
        yield { event: { case: 'snapshot', value: { queues, speedHistory: empty ? [] : history } } }
        while (!signal.aborted) {
          if (events.length) {
            yield { event: events.shift() }
          } else {
            // eslint-disable-next-line no-await-in-loop -- the fixture waits for a queue event or cancellation
            await new Promise<void>((resolve) => {
              wake = resolve
            })
          }
        }
      },
    })
  })
  return {
    advance,
    downloadQueue: createClient(DownloadQueueService, transport),
    issues: createClient(IssueService, transport),
    library: createClient(LibraryService, transport),
    publish,
    requests: createClient(RequestAdminService, transport),
    system: createClient(SystemService, transport),
  }
}
