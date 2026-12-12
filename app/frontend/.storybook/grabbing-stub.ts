import type { MessageInitShape } from '@bufbuild/protobuf'
import { createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
import type { GrabRequest, GrabResponseSchema, SearchRequest, SearchResponseSchema, SearchResultsSchema } from '@/gen/armadarr/v1/grabbing_pb'

type SearchEvent = MessageInitShape<typeof SearchResponseSchema>

const fixtureIndexer = { id: 1, name: 'Fixture indexer' }

/** `progress` yields the events before `search` resolves the results. */
export const stubGrabbing = (
  results: MessageInitShape<typeof SearchResultsSchema>,
  reply: (request: GrabRequest) => MessageInitShape<typeof GrabResponseSchema> = () => ({ result: { case: 'downloadId', value: 'fixture-download' } })
) => {
  const progress = fn(async function* fixtureProgress(_request: SearchRequest): AsyncGenerator<SearchEvent> {
    yield { event: { case: 'started', value: { indexers: [fixtureIndexer] } } }
    yield { event: { case: 'indexerSearched', value: { indexerId: fixtureIndexer.id } } }
  })
  const search = fn(async (_request: SearchRequest) => results)
  const grab = fn(async (request: GrabRequest) => reply(request))
  const client = createClient(
    GrabbingService,
    createRouterTransport((router) =>
      router.service(GrabbingService, {
        grab: (request) => grab(request),
        async *search(request) {
          yield* progress(request)
          yield { event: { case: 'results', value: await search(request) } }
        },
      })
    )
  )
  return {
    client,
    grab,
    progress,
    reset: () => {
      grab.mockClear()
      progress.mockClear()
      search.mockClear()
    },
    search,
  }
}
