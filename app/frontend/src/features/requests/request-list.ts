import { timestampDate, timestampMs } from '@bufbuild/protobuf/wkt'

import { ago } from '@/features/issues/age'
import { availability } from '@/features/library/availability'
import { seasonName } from '@/features/library/format'
import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { RequestStatus } from '@/gen/armadarr/v1/requests_pb'
import type { AdminMediaRequest, MediaRequest } from '@/gen/armadarr/v1/requests_pb'
import { m } from '@/lib/paraglide/messages'
import { getLocale } from '@/lib/paraglide/runtime'

export interface RequestRow {
  /** The login that approved or declined the request. Empty for an approval no admin made. Only the private surface reads it. */
  decidedBy?: string
  request: MediaRequest
  /** Set on the private surface only. A user never sees another requester. */
  requester?: string
}

export type RequestTab = 'all' | 'approved' | 'declined' | 'pending'

export const tabs: readonly RequestTab[] = ['pending', 'approved', 'declined', 'all']

const statusOfTab = {
  approved: RequestStatus.APPROVED,
  declined: RequestStatus.DECLINED,
  pending: RequestStatus.PENDING,
} satisfies Record<Exclude<RequestTab, 'all'>, RequestStatus>

const requestedAt = ({ request }: RequestRow) => (request.requestedAt === undefined ? 0 : timestampMs(request.requestedAt))

/** The requests of everyone, as the private surface lists them, newest first. */
export const adminRows = (requests: readonly AdminMediaRequest[]) =>
  requests.flatMap(({ decidedBy, request, requester }): RequestRow[] => (request === undefined ? [] : [{ decidedBy, request, requester }]))

/** The requests of the caller, as the public surface lists them. */
export const ownRows = (requests: readonly MediaRequest[]): RequestRow[] => requests.map((request) => ({ request }))

export const newestFirst = (rows: readonly RequestRow[]) => rows.toSorted((first, second) => requestedAt(second) - requestedAt(first))

export const inTab = (rows: readonly RequestRow[], tab: RequestTab) =>
  tab === 'all' ? rows : rows.filter(({ request }) => request.status === statusOfTab[tab])

export const countPending = (rows: readonly RequestRow[]) => inTab(rows, 'pending').length

/** The list opens on Pending while a request waits, and on All otherwise. */
export const openingTab = (rows: readonly RequestRow[]): RequestTab => (countPending(rows) > 0 ? 'pending' : 'all')

export const tabLabel = (tab: RequestTab) => {
  const labels = {
    all: m.requests_tab_all(),
    approved: m.requests_tab_approved(),
    declined: m.requests_tab_declined(),
    pending: m.requests_tab_pending(),
  }
  return labels[tab]
}

export const requestName = ({ kind, name, tmdbId }: Pick<MediaRequest, 'kind' | 'name' | 'tmdbId'>) => {
  if (name.trim() !== '') {
    return name
  }
  return kind === LibraryMediaKind.MOVIE ? m.requests_unnamed_movie({ id: tmdbId }) : m.requests_unnamed_series({ id: tmdbId })
}

export const requestWhat = (request: Pick<MediaRequest, 'kind' | 'name' | 'seasons' | 'tmdbId'>) => {
  const name = requestName(request)
  const { seasons } = request
  return seasons.length === 0 ? name : m.requests_what_series({ name, seasons: seasons.map(seasonName).join(', ').toLocaleLowerCase(getLocale()) })
}

/** What kind of title it is, its year and, for a series, the seasons asked for. */
export const requestKind = ({ kind, seasons, year }: Pick<MediaRequest, 'kind' | 'seasons' | 'year'>) =>
  [
    kind === LibraryMediaKind.MOVIE ? m.requests_kind_movie() : m.requests_kind_series(),
    year > 0 ? String(year) : '',
    seasons.map(seasonName).join(', '),
  ]
    .filter((part) => part !== '')
    .join(' · ')

/** Pending, Declined, or for an approved request what the library holds of its title. */
export const requestStatus = ({ availability: held, inLibrary, status }: Pick<MediaRequest, 'availability' | 'inLibrary' | 'status'>) => {
  if (status === RequestStatus.PENDING) {
    return { label: m.requests_status_pending(), tone: 'idle' } as const
  }
  if (status === RequestStatus.DECLINED) {
    return { label: m.requests_status_declined(), tone: 'fail' } as const
  }
  if (inLibrary) {
    const { label, tone } = availability(held)
    return { label, tone }
  }
  return { label: m.requests_status_approved(), tone: 'ok' } as const
}

const sameLogin = (first: string, second: string) => first.toLowerCase() === second.toLowerCase()

/** What was decided and by whom, where the surface reads the decider. */
const decision = ({ decidedBy = '', request, requester }: RequestRow, asked: string, age: string) => {
  const approved = request.status === RequestStatus.APPROVED
  if (requester === undefined) {
    return approved ? m.requests_line_approved_at({ age, asked }) : m.requests_line_declined_at({ age, asked })
  }
  if (approved && decidedBy === '') {
    return m.requests_line_approved_auto({ asked })
  }
  if (approved && sameLogin(decidedBy, requester)) {
    return m.requests_line_approved_on_submit({ asked })
  }
  const by = { admin: decidedBy, age, asked }
  return approved ? m.requests_line_approved_by(by) : m.requests_line_declined_by(by)
}

/** Who asked and when, then what was decided and when. A requester and a decider are named only where the surface reads them. */
export const requestLine = (row: RequestRow, now = Date.now()) => {
  const { request, requester } = row
  const since = (when: Parameters<typeof timestampDate>[0]) => ago(timestampDate(when), now)
  const age = request.requestedAt === undefined ? '' : since(request.requestedAt)
  const asked = requester === undefined ? m.requests_line_asked({ age }) : m.requests_line_asked_by({ age, requester })
  if (request.status === RequestStatus.PENDING || request.decidedAt === undefined) {
    return asked
  }
  return decision(row, asked, since(request.decidedAt))
}
