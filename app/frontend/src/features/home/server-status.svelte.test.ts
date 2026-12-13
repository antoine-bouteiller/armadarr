import { createClient, createRouterTransport } from '@connectrpc/connect'
import { expect, test, vi } from 'vite-plus/test'

import { SystemService } from '@/gen/armadarr/v1/system_pb'

import { ServerStatus } from './server-status.svelte'

test('empty streams back off to a cap, a sample resets the delay, and leaving Home cancels the pending retry', async () => {
  vi.useFakeTimers({ now: 0 })
  const starts: number[] = []
  const client = createClient(
    SystemService,
    createRouterTransport(({ service }) => {
      service(SystemService, {
        async *watchSystemStatus() {
          starts.push(Date.now())
          if (starts.length === 8) {
            yield { status: { cpuUsage: 0.25 } }
          }
        },
      })
    })
  )
  const controller = new AbortController()
  const done = new ServerStatus().watch(client, controller.signal)
  try {
    await vi.advanceTimersByTimeAsync(92_000)
    expect(starts).toEqual([0, 1000, 3000, 7000, 15_000, 31_000, 61_000, 91_000, 92_000])
    controller.abort()
    await done
    await vi.advanceTimersByTimeAsync(60_000)
    expect(starts).toHaveLength(9)
  } finally {
    controller.abort()
    vi.useRealTimers()
  }
})
