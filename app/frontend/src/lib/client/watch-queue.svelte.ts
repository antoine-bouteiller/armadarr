import { create } from '@bufbuild/protobuf'
import type { Client } from '@connectrpc/connect'

import { ClientStateSchema } from '@/gen/armadarr/v1/download_clients_pb'
import type { ClientState, DownloadItem, DownloadQueueService, WatchQueueResponse } from '@/gen/armadarr/v1/download_clients_pb'

export interface WatchedClient {
  readonly clientId: number
  readonly items: ReadonlyMap<string, DownloadItem>
  readonly state: ClientState
}

const MIN_RETRY_MS = 1000
const MAX_RETRY_MS = 30_000
const SPEED_HISTORY_SIZE = 60

/** Resolves after `ms`, or as soon as `signal` aborts. */
const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const done = () => {
      clearTimeout(timer)
      signal.removeEventListener('abort', done)
      resolve()
    }
    const timer = setTimeout(done, ms)
    signal.addEventListener('abort', done)
  })

/**
 * The download queue as `WatchQueue` reports it: client states, items and total download speed history.
 *
 * `watch` applies each stream's snapshot, then its events. It starts again from a new snapshot when the stream
 * ends, fails or sends `resync`.
 */
export class WatchQueue {
  /** Snapshots applied so far. It grows on every connection, so it also tells that the queue was read again. */
  snapshots = $state(0)
  /** The clients the queue knows, by id. Replaced, never changed in place. */
  queues = $state.raw<ReadonlyMap<number, WatchedClient>>(new Map())
  /** Up to 60 total download speeds in bytes per second, oldest first. */
  speedHistory = $state.raw<readonly bigint[]>([])

  readonly #client: Client<typeof DownloadQueueService>

  constructor(client: Client<typeof DownloadQueueService>) {
    this.#client = client
  }

  /** True once the first snapshot has arrived. */
  get loaded() {
    return this.snapshots > 0
  }

  /** Watches until `signal` aborts. It never rejects: a failed stream is retried with a capped backoff. */
  async watch(signal: AbortSignal): Promise<void> {
    let retryMs = MIN_RETRY_MS
    while (!signal.aborted) {
      let received = false
      let failed = false
      try {
        // eslint-disable-next-line no-await-in-loop -- a connection starts only after the previous one ends
        for await (const { event } of this.#client.watchQueue({}, { signal })) {
          if (event.case === 'resync') {
            break
          }
          if (event.case === 'snapshot') {
            received = true
            retryMs = MIN_RETRY_MS
          }
          this.#apply(event)
        }
      } catch {
        failed = true
      }
      if (signal.aborted) {
        return
      }
      if (failed || !received) {
        // eslint-disable-next-line no-await-in-loop -- the retry delay separates two connections
        await sleep(retryMs, signal)
        retryMs = Math.min(retryMs * 2, MAX_RETRY_MS)
      }
    }
  }

  #apply(event: WatchQueueResponse['event']) {
    switch (event.case) {
      case 'snapshot': {
        this.queues = new Map(
          event.value.queues.map((queue) => [
            queue.clientId,
            {
              clientId: queue.clientId,
              items: new Map(queue.items.map((item) => [item.id, item])),
              state: queue.state ?? create(ClientStateSchema),
            },
          ])
        )
        this.speedHistory = event.value.speedHistory
        this.snapshots += 1
        break
      }
      case 'itemsChanged': {
        const { clientId, removed, upserted } = event.value
        const current = this.#queueOf(clientId)
        const items = new Map(current.items)
        for (const id of removed) {
          items.delete(id)
        }
        for (const item of upserted) {
          items.set(item.id, item)
        }
        this.#set({ ...current, items })
        break
      }
      case 'clientStateChanged': {
        const { clientId, state } = event.value
        this.#set({ ...this.#queueOf(clientId), state: state ?? create(ClientStateSchema) })
        break
      }
      case 'clientRemoved': {
        const queues = new Map(this.queues)
        queues.delete(event.value.clientId)
        this.queues = queues
        break
      }
      case 'speedSampled': {
        this.speedHistory = [...this.speedHistory.slice(1 - SPEED_HISTORY_SIZE), event.value.bytesPerSecond]
        break
      }
      default:
    }
  }

  #queueOf(clientId: number): WatchedClient {
    return this.queues.get(clientId) ?? { clientId, items: new Map(), state: create(ClientStateSchema) }
  }

  #set(queue: WatchedClient) {
    this.queues = new Map(this.queues).set(queue.clientId, queue)
  }
}
