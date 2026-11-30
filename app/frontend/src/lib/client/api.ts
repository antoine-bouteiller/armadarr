import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { HealthService } from '@/gen/armadarr/v1/health_pb'

const transport = createConnectTransport({ baseUrl: '/api' })

export const healthClient = createClient(HealthService, transport)
