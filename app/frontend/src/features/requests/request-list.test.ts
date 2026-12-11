import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { afterEach, expect, test } from 'vite-plus/test'

import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { AdminMediaRequestSchema, MediaRequestSchema, RequestStatus } from '@/gen/armadarr/v1/requests_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import {
  adminRows,
  countPending,
  inTab,
  newestFirst,
  openingTab,
  ownRows,
  requestKind,
  requestLine,
  requestStatus,
  requestWhat,
  tabLabel,
  tabs,
} from './request-list'
import type { RequestRow } from './request-list'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const now = Date.UTC(2026, 11, 11, 12)
const hour = 3_600_000
const day = 24 * hour

type Fields = MessageInitShape<typeof MediaRequestSchema> & { askedAgo?: number; decidedAgo?: number }

const request = ({ askedAgo = hour, decidedAgo, ...fields }: Fields) =>
  create(MediaRequestSchema, {
    decidedAt: decidedAgo === undefined ? undefined : timestampFromMs(now - decidedAgo),
    id: 1,
    kind: LibraryMediaKind.MOVIE,
    name: 'Mickey 17',
    requestedAt: timestampFromMs(now - askedAgo),
    status: RequestStatus.PENDING,
    tmdbId: 696_506,
    year: 2025,
    ...fields,
  })

const row = (fields: Fields, requester?: string, decidedBy?: string): RequestRow => ({ decidedBy, request: request(fields), requester })

test('the private rows carry the requester and decider, and a request that is missing is skipped', () => {
  const rows = adminRows([
    create(AdminMediaRequestSchema, { decidedBy: 'owner@github', request: { id: 4 }, requester: 'lea@example.com' }),
    create(AdminMediaRequestSchema, { requester: 'nobody@example.com' }),
  ])

  expect(rows).toHaveLength(1)
  expect(rows[0]).toMatchObject({ decidedBy: 'owner@github', requester: 'lea@example.com' })
  expect(rows[0]?.request.id).toBe(4)
})

test('the public rows name no requester', () => {
  expect(ownRows([request({ id: 3 })]).map((own) => own.requester)).toEqual([undefined])
})

test('requests are listed newest first without changing the list they came in', () => {
  const rows = [row({ askedAgo: 2 * day, id: 1 }), row({ askedAgo: 40 * 60_000, id: 3 }), row({ askedAgo: 5 * hour, id: 2 })]

  expect(newestFirst(rows).map((listed) => listed.request.id)).toEqual([3, 2, 1])
  expect(rows.map((listed) => listed.request.id)).toEqual([1, 3, 2])
})

test('a tab shows the requests of its status, and All shows every one', () => {
  const rows = [
    row({ id: 1, status: RequestStatus.PENDING }),
    row({ id: 2, status: RequestStatus.APPROVED }),
    row({ id: 3, status: RequestStatus.DECLINED }),
    row({ id: 4, status: RequestStatus.PENDING }),
  ]

  expect(inTab(rows, 'pending').map((listed) => listed.request.id)).toEqual([1, 4])
  expect(inTab(rows, 'approved').map((listed) => listed.request.id)).toEqual([2])
  expect(inTab(rows, 'declined').map((listed) => listed.request.id)).toEqual([3])
  expect(inTab(rows, 'all')).toHaveLength(4)
  expect(countPending(rows)).toBe(2)
})

test('the list opens on Pending while a request waits, and on All otherwise', () => {
  expect(openingTab([row({ id: 1, status: RequestStatus.APPROVED }), row({ id: 2, status: RequestStatus.PENDING })])).toBe('pending')
  expect(openingTab([row({ id: 1, status: RequestStatus.APPROVED })])).toBe('all')
  expect(openingTab([])).toBe('all')
})

test('a tab is worded in the locale', () => {
  expect(tabs.map(tabLabel)).toEqual(['Pending', 'Approved', 'Declined', 'All'])

  void setLocale('fr', { reload: false })

  expect(tabLabel('pending')).toBe('En attente')
})

test('a movie is named by its title and a series by its title and seasons', () => {
  expect(requestWhat({ kind: LibraryMediaKind.MOVIE, name: 'Mickey 17', seasons: [], tmdbId: 1 })).toBe('Mickey 17')
  expect(requestWhat({ kind: LibraryMediaKind.SERIES, name: 'The Last of Us', seasons: [2], tmdbId: 2 })).toBe('The Last of Us season 2')
  expect(requestWhat({ kind: LibraryMediaKind.SERIES, name: 'Silo', seasons: [1, 3], tmdbId: 3 })).toBe('Silo season 1, season 3')

  void setLocale('fr', { reload: false })

  expect(requestWhat({ kind: LibraryMediaKind.SERIES, name: 'Silo', seasons: [2], tmdbId: 3 })).toBe('Silo saison 2')
})

test('the kind line holds the kind, the year and the seasons asked for', () => {
  expect(requestKind({ kind: LibraryMediaKind.MOVIE, seasons: [], year: 2025 })).toBe('Movie · 2025')
  expect(requestKind({ kind: LibraryMediaKind.SERIES, seasons: [2, 3], year: 2023 })).toBe('Series · 2023 · Season 2, Season 3')
  expect(requestKind({ kind: LibraryMediaKind.SERIES, seasons: [1], year: 0 })).toBe('Series · Season 1')
})

test('the status is Pending, Declined, or what the library holds of an approved title', () => {
  expect(requestStatus(request({ status: RequestStatus.PENDING }))).toEqual({ label: 'Pending', tone: 'idle' })
  expect(requestStatus(request({ status: RequestStatus.DECLINED }))).toEqual({ label: 'Declined', tone: 'fail' })
  expect(requestStatus(request({ availability: LibraryAvailability.AVAILABLE, inLibrary: true, status: RequestStatus.APPROVED }))).toEqual({
    label: 'Available',
    tone: 'ok',
  })
  expect(requestStatus(request({ availability: LibraryAvailability.MISSING, inLibrary: true, status: RequestStatus.APPROVED }))).toEqual({
    label: 'Missing',
    tone: 'fail',
  })
  expect(requestStatus(request({ status: RequestStatus.APPROVED }))).toEqual({ label: 'Approved', tone: 'ok' })
})

test('a pending request says who asked and when', () => {
  expect(requestLine(row({ askedAgo: 5 * hour }, 'hugo@example.com'), now)).toBe('hugo@example.com · 5 h ago')
  expect(requestLine(row({ askedAgo: 2 * day }), now)).toBe('Requested 2 d ago')
})

test('an approval names who made it, or that it was automatic or made on submit', () => {
  const approved = { askedAgo: 9 * day, decidedAgo: 8 * day, status: RequestStatus.APPROVED }

  expect(requestLine(row(approved, 'lea@example.com', 'owner@github'), now)).toBe('lea@example.com · 9 d ago · Approved by owner@github · 8 d ago')
  expect(requestLine(row({ ...approved, askedAgo: 6 * day, decidedAgo: 6 * day }, 'nina@example.com', ''), now)).toBe(
    'nina@example.com · 6 d ago · Approved automatically'
  )
  expect(requestLine(row({ ...approved, askedAgo: 20 * day, decidedAgo: 20 * day }, 'Ana@Example.com', 'ana@example.com'), now)).toBe(
    'Ana@Example.com · 20 d ago · Approved on submit'
  )
})

test('a decline names who made it', () => {
  expect(requestLine(row({ askedAgo: 4 * day, decidedAgo: 3 * day, status: RequestStatus.DECLINED }, 'lea@example.com', 'owner@github'), now)).toBe(
    'lea@example.com · 4 d ago · Declined by owner@github · 3 d ago'
  )
})

test('the public line shows only when it was asked and decided', () => {
  expect(requestLine(row({ askedAgo: 9 * day, decidedAgo: 8 * day, status: RequestStatus.APPROVED }), now)).toBe(
    'Requested 9 d ago · Approved 8 d ago'
  )
  expect(requestLine(row({ askedAgo: 4 * day, decidedAgo: 3 * day, status: RequestStatus.DECLINED }), now)).toBe(
    'Requested 4 d ago · Declined 3 d ago'
  )
})

test('a line is worded in the locale', () => {
  void setLocale('fr', { reload: false })

  expect(requestLine(row({ askedAgo: 2 * day }), now)).toBe('Demandée il y a 2 j')
})
