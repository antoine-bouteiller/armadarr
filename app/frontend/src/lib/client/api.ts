import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { HealthService } from '@/gen/armadarr/v1/health_pb'
import { SessionService } from '@/gen/armadarr/v1/session_pb'

const baseUrl = '/api'

export const healthClient = createClient(HealthService, createConnectTransport({ baseUrl }))

export const getSession = (fetch: typeof globalThis.fetch) => createClient(SessionService, createConnectTransport({ baseUrl, fetch })).getSession({})
