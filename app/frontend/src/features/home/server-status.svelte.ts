import type { Client } from '@connectrpc/connect'

import type { SystemService, SystemStatus } from '@/gen/armadarr/v1/system_pb'
import { connectMessage } from '@/lib/i18n/error-message'
import { m } from '@/lib/paraglide/messages'

const MIN_RETRY_MS = 1000
const MAX_RETRY_MS = 30_000

const wait = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const done = () => {
      clearTimeout(timer)
      signal.removeEventListener('abort', done)
      resolve()
    }
    const timer = setTimeout(done, ms)
    signal.addEventListener('abort', done)
  })

export class ServerStatus {
  value = $state.raw<SystemStatus>()
  failure = $state<string>()

  async watch(client: Client<typeof SystemService>, signal: AbortSignal) {
    let delay = MIN_RETRY_MS
    while (!signal.aborted) {
      try {
        // eslint-disable-next-line no-await-in-loop -- only one connection may be live
        for await (const { status } of client.watchSystemStatus({}, { signal })) {
          if (status) {
            delay = MIN_RETRY_MS
            this.value = status
            this.failure = undefined
          }
        }
        if (!signal.aborted) {
          this.failure = m.home_status_ended()
        }
      } catch (error) {
        if (!signal.aborted) {
          this.failure = connectMessage(error)
        }
      }
      if (signal.aborted) {
        return
      }
      // eslint-disable-next-line no-await-in-loop -- separate consecutive connections
      await wait(delay, signal)
      delay = Math.min(MAX_RETRY_MS, delay * 2)
    }
  }
}
