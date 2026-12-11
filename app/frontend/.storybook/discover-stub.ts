import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { ListDiscoverResponseSchema, ListPersonTitlesResponseSchema, RequestService, SearchGlobalResponseSchema } from '@/gen/armadarr/v1/requests_pb'
import type { DiscoverRowSchema, ListPersonTitlesRequest, SearchGlobalRequest, SearchRowSchema } from '@/gen/armadarr/v1/requests_pb'

export type DiscoverRowInit = MessageInitShape<typeof DiscoverRowSchema>
export type SearchRowInit = MessageInitShape<typeof SearchRowSchema>

interface PersonInit {
  name: string
  titles: readonly SearchRowInit[]
}

interface Seed {
  /** The four rows ListDiscover answers with. */
  discover?: readonly DiscoverRowInit[]
  /** Runs before each ListDiscover answers. Throwing fails the call. */
  listDiscover?: () => void
  /** The people ListPersonTitles knows, by TMDB id. */
  persons?: Readonly<Record<number, PersonInit>>
  /** What SearchGlobal answers. The answer may be held until a story releases it. */
  search?: (request: SearchGlobalRequest) => readonly SearchRowInit[] | Promise<readonly SearchRowInit[]>
}

/** Discover and global search over a router transport. */
export const stubDiscover = ({ discover = [], listDiscover: beforeDiscover, persons = {}, search = () => [] }: Seed = {}) => {
  const listDiscover = fn(async () => {
    beforeDiscover?.()
    return create(ListDiscoverResponseSchema, { rows: discover.map((row) => row) })
  })
  const searchGlobal = fn(async (request: SearchGlobalRequest) => create(SearchGlobalResponseSchema, { rows: [...(await search(request))] }))
  const listPersonTitles = fn(async ({ personId }: ListPersonTitlesRequest) => {
    const person = persons[personId]
    if (person === undefined) {
      throw new ConnectError('TMDB does not know the person', Code.NotFound)
    }
    return create(ListPersonTitlesResponseSchema, { name: person.name, titles: [...person.titles] })
  })

  const transport = createRouterTransport(({ service }) => {
    service(RequestService, { listDiscover, listPersonTitles, searchGlobal })
  })

  const mocks = [listDiscover, listPersonTitles, searchGlobal]

  return {
    client: createClient(RequestService, transport),
    listDiscover,
    listPersonTitles,
    reset() {
      for (const mock of mocks) {
        mock.mockClear()
      }
    },
    searchGlobal,
  }
}
