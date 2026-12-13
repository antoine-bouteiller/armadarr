import { create } from '@bufbuild/protobuf'
import { ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { afterEach, beforeEach, expect, test, vi } from 'vite-plus/test'

import { ConnectionStatus, DownloadQueueService, DownloadStatus, WatchQueueResponseSchema } from '@/gen/armadarr/v1/download_clients_pb'

import { WatchQueue } from './watch-queue.svelte'

type Event = NonNullable<Parameters<typeof create<typeof WatchQueueResponseSchema>>[1]>['event']

const item = (id: string, name = id) => ({ id, name, status: DownloadStatus.DOWNLOADING })
const connected = { status: ConnectionStatus.CONNECTED }
const snapshot = (...queues: { clientId: number; items?: ReturnType<typeof item>[] }[]): Event => ({
  case: 'snapshot',
  value: { queues: queues.map((queue) => ({ ...queue, state: connected })) },
})

/** One connection: the events it sends, then how it ends. A hanging connection stays open until aborted. */
interface Connection {
  end: 'close' | 'fail' | 'hang'
  events: Event[]
}

const fakeClient = (...connections: Connection[]) => {
  const watchQueue = vi.fn()
  const client = createClient(
    DownloadQueueService,
    createRouterTransport(({ service }) => {
      service(DownloadQueueService, {
        async *watchQueue(_request, context) {
          const connection = connections[Math.min(watchQueue.mock.calls.length, connections.length - 1)]
          watchQueue()
          for (const event of connection.events) {
            yield create(WatchQueueResponseSchema, { event })
          }
          if (connection.end === 'fail') {
            throw new ConnectError('stream failed')
          }
          if (connection.end === 'hang') {
            await new Promise((resolve) => context.signal.addEventListener('abort', resolve))
          }
        },
      })
    })
  )
  return { client, watchQueue }
}

const run = (queue: WatchQueue) => {
  const controller = new AbortController()
  return { controller, done: queue.watch(controller.signal) }
}

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

test('applies the snapshot, then each event', async () => {
  const { client } = fakeClient({
    end: 'hang',
    events: [
      snapshot({ clientId: 1, items: [item('1'), item('2')] }, { clientId: 2 }),
      { case: 'itemsChanged', value: { clientId: 1, removed: ['1'], upserted: [item('2', 'renamed'), item('3')] } },
      { case: 'clientStateChanged', value: { clientId: 2, state: { error: 'refused', status: ConnectionStatus.UNREACHABLE } } },
      { case: 'clientStateChanged', value: { clientId: 3, state: { status: ConnectionStatus.CONNECTING } } },
      { case: 'clientRemoved', value: { clientId: 1 } },
    ],
  })
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  await vi.waitFor(() => expect([...queue.queues.keys()]).toEqual([2, 3]))

  expect(queue.queues.get(2)?.state.error).toBe('refused')
  expect(queue.queues.get(3)?.state.status).toBe(ConnectionStatus.CONNECTING)
  controller.abort()
  await done
})

test('keeps the items an itemsChanged event did not touch', async () => {
  const { client } = fakeClient({
    end: 'hang',
    events: [
      snapshot({ clientId: 1, items: [item('1'), item('2'), item('4', 'untouched')] }),
      { case: 'itemsChanged', value: { clientId: 1, removed: ['1'], upserted: [item('3'), item('2', 'renamed')] } },
    ],
  })
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  await vi.waitFor(() => expect(queue.queues.get(1)?.items.has('1')).toBe(false))

  expect([...(queue.queues.get(1)?.items.values() ?? [])].map((entry) => entry.name)).toEqual(['renamed', 'untouched', '3'])
  controller.abort()
  await done
})

test('starts with the server history and retains the latest 60 samples', async () => {
  const history = Array.from({ length: 59 }, (_sample, index) => BigInt(index + 1))
  const { client } = fakeClient({
    end: 'hang',
    events: [
      { case: 'snapshot', value: { speedHistory: history } },
      { case: 'speedSampled', value: { bytesPerSecond: 5_000_000_000n } },
      { case: 'speedSampled', value: { bytesPerSecond: 0n } },
    ],
  })
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  try {
    await vi.waitFor(() => expect(queue.speedHistory).toEqual([...history.slice(1), 5_000_000_000n, 0n]))
  } finally {
    controller.abort()
    await done
  }
})

test('starts again from the new snapshot at once after a resync', async () => {
  const { client, watchQueue } = fakeClient(
    {
      end: 'close',
      events: [
        { case: 'snapshot', value: { queues: [{ clientId: 1, items: [item('old')] }], speedHistory: [1n, 2n] } },
        { case: 'resync', value: {} },
      ],
    },
    { end: 'hang', events: [{ case: 'snapshot', value: { queues: [{ clientId: 1, items: [item('new')] }], speedHistory: [2n, 3n] } }] }
  )
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  await vi.waitFor(() => expect(queue.snapshots).toBe(2))

  expect(watchQueue).toHaveBeenCalledTimes(2)
  expect([...(queue.queues.get(1)?.items.keys() ?? [])]).toEqual(['new'])
  controller.abort()
  await done
  expect(queue.speedHistory).toEqual([2n, 3n])
})

test('reconnects when the stream ends after a snapshot', async () => {
  const { client } = fakeClient(
    { end: 'close', events: [snapshot({ clientId: 1 })] },
    { end: 'hang', events: [snapshot({ clientId: 1 }, { clientId: 2 })] }
  )
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  await vi.waitFor(() => expect(queue.queues.size).toBe(2))

  controller.abort()
  await done
})

test('retries a failing stream with a growing delay, and resets it after a snapshot', async () => {
  const { client, watchQueue } = fakeClient(
    { end: 'fail', events: [] },
    { end: 'fail', events: [] },
    { end: 'fail', events: [snapshot({ clientId: 1 })] },
    { end: 'hang', events: [snapshot({ clientId: 1 })] }
  )
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)

  await vi.advanceTimersByTimeAsync(0)
  expect(watchQueue).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(999)
  expect(watchQueue).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(watchQueue).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1999)
  expect(watchQueue).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1)
  expect(watchQueue).toHaveBeenCalledTimes(3)
  expect(queue.snapshots).toBe(1)
  // The third stream delivered a snapshot before it failed, so the next retry is back to 1 s.
  await vi.advanceTimersByTimeAsync(1000)
  expect(watchQueue).toHaveBeenCalledTimes(4)
  controller.abort()
  await done
})

test('stops, and connects no more, once the signal aborts, even while waiting to retry', async () => {
  const { client, watchQueue } = fakeClient({ end: 'fail', events: [] })
  const queue = new WatchQueue(client)
  const { controller, done } = run(queue)
  await vi.advanceTimersByTimeAsync(0)

  controller.abort()
  await done
  await vi.advanceTimersByTimeAsync(60_000)
  expect(watchQueue).toHaveBeenCalledTimes(1)
})

test('does not connect when the signal is already aborted', async () => {
  const { client, watchQueue } = fakeClient({ end: 'hang', events: [] })
  const controller = new AbortController()
  controller.abort()

  await new WatchQueue(client).watch(controller.signal)

  expect(watchQueue).not.toHaveBeenCalled()
})
