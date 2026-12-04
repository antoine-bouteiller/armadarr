import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { HealthService } from '@/gen/armadarr/v1/health_pb'
import { IssueService } from '@/gen/armadarr/v1/issues_pb'
import { ProfileService, ProfileSyncService } from '@/gen/armadarr/v1/profiles_pb'
import { SessionService } from '@/gen/armadarr/v1/session_pb'
import { TaskService } from '@/gen/armadarr/v1/tasks_pb'

const baseUrl = '/api'

const transport = createConnectTransport({ baseUrl })

export const healthClient = createClient(HealthService, transport)
export const issueClient = createClient(IssueService, transport)
export const profileClient = createClient(ProfileService, transport)
export const profileSyncClient = createClient(ProfileSyncService, transport)
export const taskClient = createClient(TaskService, transport)

export const getSession = (fetch: typeof globalThis.fetch) => createClient(SessionService, createConnectTransport({ baseUrl, fetch })).getSession({})
