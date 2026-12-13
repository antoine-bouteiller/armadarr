import { ConnectionStatus } from '@/gen/armadarr/v1/download_clients_pb'
import type { DownloadItem } from '@/gen/armadarr/v1/download_clients_pb'
import type { WatchedClient } from '@/lib/client/watch-queue.svelte'

export interface QueueRow {
  connected: boolean
  item: DownloadItem
  key: string
}

/** Item IDs belong to a client, not to the combined queue. */
export const queueRows = (clients: Iterable<WatchedClient>): QueueRow[] =>
  [...clients].flatMap(({ clientId, items, state }) =>
    [...items.values()].map((item) => ({ connected: state.status === ConnectionStatus.CONNECTED, item, key: `${clientId}/${item.id}` }))
  )
