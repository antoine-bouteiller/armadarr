import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { LibraryAvailability, LibraryMediaKind, LibrarySettingsService, RootFolderSchema } from '@/gen/armadarr/v1/library_pb'
import {
  AdminMediaRequestSchema,
  MediaRequestSchema,
  RequestAdminService,
  RequestService,
  RequestStatus,
  RequestUserSchema,
  TitlePlacementSchema,
} from '@/gen/armadarr/v1/requests_pb'
import type {
  ApproveRequestRequest,
  DeclineRequestRequest,
  GetPlacementRequest,
  UpdateRequestDefaultsRequest,
  UpdateUserRequest,
  WithdrawRequestRequest,
} from '@/gen/armadarr/v1/requests_pb'

import { stubLibrary } from './library-stub'

type PlacementInit = MessageInitShape<typeof TitlePlacementSchema>

export interface StoredRequest {
  /** How long before now the request was decided. */
  decided?: number
  /** The login that decided it. Empty for an approval no admin made. */
  decidedBy?: string
  id: number
  availability?: LibraryAvailability
  inLibrary?: boolean
  kind: LibraryMediaKind
  name: string
  /** How long before now the request was made. */
  asked: number
  requester: string
  seasons?: readonly number[]
  status: RequestStatus
  tmdbId: number
  year: number
}

export interface StoredUser {
  autoApprove: boolean
  joinedAt: number
  email: string
  id: number
  requestCount: number
}

interface Seed {
  /** The add defaults a title outside the library is placed with. */
  defaults?: { movie: PlacementInit; series: PlacementInit }
  /** Who signed in, on the public surface. Its listing holds only their requests. */
  me?: string
  /** Runs before the server lists requests. Throwing fails the call. */
  listRequests?: () => void
  requests?: readonly StoredRequest[]
  requestDefaults?: boolean
  users?: readonly StoredUser[]
  beforeUpdateDefaults?: () => Promise<void>
}

const rootFolderSeed = [
  { id: 1, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/media/library/movies' },
  { id: 2, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/usb/movies' },
  { id: 3, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/media/library/series' },
  { id: 4, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/usb/series' },
]

const defaultsSeed = {
  movie: { qualityProfileId: 1, rootFolderId: 1 },
  series: { qualityProfileId: 1, rootFolderId: 3 },
}

const missing = (code: Code) => new ConnectError('no such request', code)

/** The request, user and settings services over a router transport, answering for what a story seeds and changing it as the admin or the user does. */
export const stubRequestList = ({
  beforeUpdateDefaults,
  defaults = defaultsSeed,
  listRequests: beforeList,
  me,
  requestDefaults = false,
  requests: requestSeed = [],
  users: userSeed = [],
}: Seed = {}) => {
  let requests: StoredRequest[] = []
  let users: StoredUser[] = []
  let autoApprove = requestDefaults
  const reseed = () => {
    requests = requestSeed.map((request) => ({ ...request }))
    users = userSeed.map((user) => ({ ...user }))
    autoApprove = requestDefaults
  }
  reseed()

  const library = stubLibrary({})

  const mediaRequest = (stored: StoredRequest) =>
    create(MediaRequestSchema, {
      availability: stored.availability ?? LibraryAvailability.UNSPECIFIED,
      decidedAt: stored.decided === undefined ? undefined : timestampFromMs(Date.now() - stored.decided),
      id: stored.id,
      inLibrary: stored.inLibrary ?? false,
      kind: stored.kind,
      name: stored.name,
      requestedAt: timestampFromMs(Date.now() - stored.asked),
      seasons: [...(stored.seasons ?? [])],
      status: stored.status,
      tmdbId: stored.tmdbId,
      year: stored.year,
    })

  const found = (id: number, code = Code.NotFound) => {
    const stored = requests.find((candidate) => candidate.id === id)
    if (stored === undefined) {
      throw missing(code)
    }
    return stored
  }
  const pending = (id: number) => {
    const stored = found(id)
    if (stored.status !== RequestStatus.PENDING) {
      throw new ConnectError('the request is not pending', Code.FailedPrecondition)
    }
    return stored
  }

  const listRequests = fn(async () => {
    beforeList?.()
    return {
      requests: requests.map((stored) =>
        create(AdminMediaRequestSchema, { decidedBy: stored.decidedBy ?? '', request: mediaRequest(stored), requester: stored.requester })
      ),
    }
  })
  const listMyRequests = fn(async () => ({
    requests: requests.filter((stored) => stored.requester === me).map(mediaRequest),
  }))
  const approveRequest = fn(async (request: ApproveRequestRequest) => {
    const stored = pending(request.id)
    stored.status = RequestStatus.APPROVED
    stored.decided = 0
    stored.decidedBy = 'owner@github'
    stored.inLibrary = true
    return {}
  })
  const declineRequest = fn(async (request: DeclineRequestRequest) => {
    const stored = pending(request.id)
    stored.status = RequestStatus.DECLINED
    stored.decided = 0
    stored.decidedBy = 'owner@github'
    return {}
  })
  const withdrawRequest = fn(async (request: WithdrawRequestRequest) => {
    const stored = found(request.id)
    if (stored.requester !== me) {
      throw missing(Code.NotFound)
    }
    pending(request.id)
    requests = requests.filter((candidate) => candidate !== stored)
    return {}
  })
  const getPlacement = fn(async (request: GetPlacementRequest) => {
    const held = requests.find((candidate) => candidate.kind === request.kind && candidate.tmdbId === request.tmdbId && candidate.inLibrary)
    if (held !== undefined) {
      return { placement: { case: 'libraryId' as const, value: held.id } }
    }
    const placement = request.kind === LibraryMediaKind.MOVIE ? defaults.movie : defaults.series
    return { placement: { case: 'defaults' as const, value: create(TitlePlacementSchema, placement) } }
  })
  const listRootFolders = fn(async () => ({ rootFolders: rootFolderSeed.map((folder) => create(RootFolderSchema, folder)) }))

  const listUsers = fn(async () => ({
    users: users.map((user) =>
      create(RequestUserSchema, {
        autoApprove: user.autoApprove,
        createdAt: timestampFromMs(user.joinedAt),
        email: user.email,
        id: user.id,
        requestCount: user.requestCount,
      })
    ),
  }))
  const updateUser = fn(async (request: UpdateUserRequest) => {
    const user = users.find((candidate) => candidate.id === request.id)
    if (user === undefined) {
      throw missing(Code.NotFound)
    }
    user.autoApprove = request.autoApprove
    return {}
  })
  const getRequestDefaults = fn(async () => ({ defaults: { autoApprove } }))
  const updateRequestDefaults = fn(async (request: UpdateRequestDefaultsRequest) => {
    await beforeUpdateDefaults?.()
    autoApprove = request.defaults?.autoApprove ?? false
    return {}
  })

  const transport = createRouterTransport(({ service }) => {
    service(RequestService, { listMyRequests, withdrawRequest })
    service(RequestAdminService, {
      approveRequest,
      declineRequest,
      getPlacement,
      getRequestDefaults,
      listRequests,
      listUsers,
      updateRequestDefaults,
      updateUser,
    })
    service(LibrarySettingsService, { listRootFolders })
  })

  const mocks = [
    approveRequest,
    declineRequest,
    getPlacement,
    getRequestDefaults,
    listMyRequests,
    listRequests,
    listRootFolders,
    listUsers,
    updateRequestDefaults,
    updateUser,
    withdrawRequest,
  ]

  return {
    admin: createClient(RequestAdminService, transport),
    approveRequest,
    declineRequest,
    getPlacement,
    getRequestDefaults,
    listMyRequests,
    listRequests,
    listRootFolders,
    listUsers,
    profiles: library.profiles,
    requests: createClient(RequestService, transport),
    reset() {
      reseed()
      library.reset()
      for (const mock of mocks) {
        mock.mockClear()
      }
    },
    settings: createClient(LibrarySettingsService, transport),
    updateRequestDefaults,
    updateUser,
    withdrawRequest,
  }
}
