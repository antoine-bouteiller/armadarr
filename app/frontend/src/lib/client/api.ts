import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { IssueService } from '@/gen/armadarr/v1/issues_pb'
import { LibraryService, LibrarySettingsService } from '@/gen/armadarr/v1/library_pb'
import { ProfileService, ProfileSyncService } from '@/gen/armadarr/v1/profiles_pb'
import { RequestAdminService, RequestService } from '@/gen/armadarr/v1/requests_pb'
import { SessionService } from '@/gen/armadarr/v1/session_pb'
import { SystemService } from '@/gen/armadarr/v1/system_pb'
import { TaskService } from '@/gen/armadarr/v1/tasks_pb'

const baseUrl = '/api'

const transport = createConnectTransport({ baseUrl })

export const issueClient = createClient(IssueService, transport)
export const libraryClient = createClient(LibraryService, transport)
export const librarySettingsClient = createClient(LibrarySettingsService, transport)
export const profileClient = createClient(ProfileService, transport)
export const profileSyncClient = createClient(ProfileSyncService, transport)
export const requestAdminClient = createClient(RequestAdminService, transport)
export const requestClient = createClient(RequestService, transport)
export const sessionClient = createClient(SessionService, transport)
export const systemClient = createClient(SystemService, transport)
export const taskClient = createClient(TaskService, transport)

export const getSession = (fetch: typeof globalThis.fetch) => createClient(SessionService, createConnectTransport({ baseUrl, fetch })).getSession({})
