import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'

export const grabbingClient = createClient(GrabbingService, createConnectTransport({ baseUrl: '/api' }))
