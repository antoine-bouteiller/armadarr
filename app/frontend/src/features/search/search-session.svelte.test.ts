import { create } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { afterEach, beforeEach, expect, test, vi } from 'vite-plus/test'

import { RequestService, SearchKind, SearchRowSchema } from '@/gen/armadarr/v1/requests_pb'
import type { ListPersonTitlesRequest, SearchGlobalRequest } from '@/gen/armadarr/v1/requests_pb'

import { SearchSession } from './search-session.svelte'

const row = (tmdbId: number, name = `n${tmdbId}`) => create(SearchRowSchema, { kind: SearchKind.MOVIE, name, tmdbId })

interface Held {
  query: string
  release: (names: string[] | Error) => void
}

/** A server that answers each search only when the test releases it. */
const heldServer = () => {
  const held: Held[] = []
  const searchGlobal = vi.fn(
    (request: SearchGlobalRequest) =>
      new Promise<{ rows: ReturnType<typeof row>[] }>((resolve, reject) => {
        held.push({
          query: request.query,
          release: (answer) => (answer instanceof Error ? reject(answer) : resolve({ rows: answer.map((name, index) => row(index + 1, name)) })),
        })
      })
  )
  const listPersonTitles = vi.fn(async (request: ListPersonTitlesRequest) => {
    if (request.personId === 404) {
      throw new ConnectError('TMDB does not know the person', Code.NotFound)
    }
    return { name: 'Ana Ruiz', titles: [row(1), row(2)] }
  })
  const client = createClient(
    RequestService,
    createRouterTransport(({ service }) => {
      service(RequestService, { listPersonTitles, searchGlobal })
    })
  )
  return { client, held, listPersonTitles, searchGlobal }
}

const flush = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

test('typing asks for the text once it pauses, and shows the answer', async () => {
  const { client, held, searchGlobal } = heldServer()
  const session = new SearchSession(client, 250)

  session.input('d')
  session.input('du')
  session.input('dune')
  expect(session.searching).toBe(true)
  expect(session.rows).toBeUndefined()
  await vi.advanceTimersByTimeAsync(249)
  expect(searchGlobal).not.toHaveBeenCalled()

  await vi.advanceTimersByTimeAsync(1)
  expect(searchGlobal).toHaveBeenCalledTimes(1)
  expect(held.map(({ query }) => query)).toEqual(['dune'])

  held[0]?.release(['Dune'])
  await flush()
  expect(session.rows?.map((found) => found.name)).toEqual(['Dune'])
  expect(session.searching).toBe(false)
})

test('only the answer to the current text is shown, even when an older one arrives last', async () => {
  const { client, held } = heldServer()
  const session = new SearchSession(client, 250)

  session.input('dun')
  await vi.advanceTimersByTimeAsync(250)
  session.input('dune')
  await vi.advanceTimersByTimeAsync(250)
  expect(held.map(({ query }) => query)).toEqual(['dun', 'dune'])

  held[1]?.release(['Dune'])
  await flush()
  held[0]?.release(['Dun Laoghaire'])
  await flush()

  expect(session.rows?.map((found) => found.name)).toEqual(['Dune'])
})

test('an answer to older text is dropped while the newer one is still waited for', async () => {
  const { client, held } = heldServer()
  const session = new SearchSession(client, 250)

  session.input('dun')
  await vi.advanceTimersByTimeAsync(250)
  session.input('dune')
  held[0]?.release(['Dun Laoghaire'])
  await flush()

  expect(session.rows).toBeUndefined()
  expect(session.searching).toBe(true)
})

test('a blank text has no rows and asks for nothing', async () => {
  const { client, searchGlobal } = heldServer()
  const session = new SearchSession(client, 250)

  session.input('   ')
  await vi.advanceTimersByTimeAsync(1000)

  expect(searchGlobal).not.toHaveBeenCalled()
  expect(session.rows).toEqual([])
  expect(session.searching).toBe(false)
})

test('a failed search reports its message, and retrying asks again', async () => {
  const { client, held } = heldServer()
  const session = new SearchSession(client, 250)

  session.input('dune')
  await vi.advanceTimersByTimeAsync(250)
  held[0]?.release(new ConnectError('TMDB is not answering', Code.Unavailable))
  await flush()
  expect(session.failure).toBe('Something went wrong. TMDB is not answering')
  expect(session.searching).toBe(false)

  session.retry()
  expect(session.failure).toBeUndefined()
  await flush()
  held[1]?.release(['Dune'])
  await flush()
  expect(session.rows?.map((found) => found.name)).toEqual(['Dune'])
})

test('text set from outside waits until the results are shown, and is asked for once', async () => {
  const { client, held, searchGlobal } = heldServer()
  const session = new SearchSession(client, 250)

  session.set('dune')
  await vi.advanceTimersByTimeAsync(1000)
  expect(searchGlobal).not.toHaveBeenCalled()

  session.ensure()
  session.ensure()
  await flush()
  expect(searchGlobal).toHaveBeenCalledTimes(1)
  held[0]?.release(['Dune'])
  await flush()
  session.ensure()
  await flush()
  expect(searchGlobal).toHaveBeenCalledTimes(1)
  expect(session.rows).toHaveLength(1)
})

test('setting the text it already has keeps its answer', async () => {
  const { client, held } = heldServer()
  const session = new SearchSession(client, 250)
  session.set('dune')
  session.ensure()
  await flush()
  held[0]?.release(['Dune'])
  await flush()

  session.set('dune')

  expect(session.rows).toHaveLength(1)
})

test('a person shows their titles, and typing leaves them', async () => {
  const { client, listPersonTitles } = heldServer()
  const session = new SearchSession(client, 250)

  const opened = session.showPerson(7)
  expect(session.person).toBe(7)
  expect(session.titles).toBeUndefined()
  await opened
  expect(listPersonTitles).toHaveBeenCalledTimes(1)
  expect(session.titles).toMatchObject({ id: 7, name: 'Ana Ruiz' })
  expect(session.titles?.titles).toHaveLength(2)

  session.input('dune')
  expect(session.person).toBeUndefined()
  expect(session.titles).toBeUndefined()
})

test('a person TMDB does not know reports the failure', async () => {
  const { client } = heldServer()
  const session = new SearchSession(client, 250)

  await session.showPerson(404)

  expect(session.titlesFailure).toBe('Something went wrong. TMDB does not know the person')
  expect(session.titles).toBeUndefined()
})

test('leaving a person before their titles arrive drops them', async () => {
  const { client } = heldServer()
  const session = new SearchSession(client, 250)

  const opened = session.showPerson(7)
  session.hidePerson()
  await opened

  expect(session.person).toBeUndefined()
  expect(session.titles).toBeUndefined()
})

test('disposing a search cancels text still in the debounce window', async () => {
  const { client, searchGlobal } = heldServer()
  const session = new SearchSession(client)
  session.input('dune')
  session.dispose()
  await vi.advanceTimersByTimeAsync(250)
  expect(searchGlobal).not.toHaveBeenCalled()
})

test('superseded and disposed reads are aborted even if their transport still answers', async () => {
  const { client } = heldServer()
  const search = Promise.withResolvers<Awaited<ReturnType<typeof client.searchGlobal>>>()
  const credits = Promise.withResolvers<Awaited<ReturnType<typeof client.listPersonTitles>>>()
  const searchGlobal = vi.fn<typeof client.searchGlobal>(() => search.promise)
  const listPersonTitles = vi.fn<typeof client.listPersonTitles>(() => credits.promise)
  const session = new SearchSession({ ...client, listPersonTitles, searchGlobal })
  session.set('dun')
  session.ensure()
  session.input('dune')
  expect(searchGlobal.mock.calls[0]?.[1]?.signal?.aborted).toBe(true)
  const first = session.showPerson(7)
  const second = session.showPerson(8)
  expect(listPersonTitles.mock.calls[0]?.[1]?.signal?.aborted).toBe(true)
  session.dispose()
  expect(listPersonTitles.mock.calls[1]?.[1]?.signal?.aborted).toBe(true)
  search.resolve({ $typeName: 'armadarr.v1.SearchGlobalResponse', rows: [row(1)] })
  credits.resolve({ $typeName: 'armadarr.v1.ListPersonTitlesResponse', name: 'Ana Ruiz', titles: [row(2)] })
  await Promise.all([first, second])
  expect(session.rows).toBeUndefined()
  expect(session.titles).toBeUndefined()
})
