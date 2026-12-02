import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { DownloadClientService, DownloadQueueService } from '@/gen/armadarr/v1/download_clients_pb'

const transport = createConnectTransport({ baseUrl: '/api' })

export const downloadClient = createClient(DownloadClientService, transport)
export const downloadQueue = createClient(DownloadQueueService, transport)
