import type { Client } from '@connectrpc/connect'

import type { Issue, IssueService } from '@/gen/armadarr/v1/issues_pb'
import type { WatchQueue } from '@/lib/client/watch-queue.svelte'

export const observePollerIssues = (service: () => Client<typeof IssueService>, queue: () => WatchQueue) => {
  let listed = $state.raw<ReadonlyMap<number, Issue>>(new Map())
  const connections = $derived(JSON.stringify([...queue().queues].map(([id, { state }]) => [id, state.status, state.sessionId, state.error])))

  $effect(() => {
    const client = service()
    // eslint-disable-next-line no-meaningless-void-operator -- reading connections re-runs the effect when a queue reconnects
    void connections
    const controller = new AbortController()
    const { signal } = controller
    let loading = false
    const load = async () => {
      if (loading) {
        return
      }
      loading = true
      try {
        const { issues } = await client.listIssues({ includeDismissed: true }, { signal })
        if (!signal.aborted) {
          listed = new Map(issues.filter((issue) => issue.source === 'downloads.poller').map((issue) => [Number(issue.scope), issue]))
        }
      } catch {
        // Keep the last issue list until the next successful read.
      } finally {
        loading = false
      }
    }
    void load()
    const refresh = setInterval(() => void load(), 5000)
    return () => {
      clearInterval(refresh)
      controller.abort()
    }
  })

  return () => listed
}
