import type { MessageInitShape } from '@bufbuild/protobuf'
import { createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { GrabbingService } from '@/gen/armadarr/v1/grabbing_pb'
import type { GrabRequest, GrabResponseSchema, SearchRequest, SearchResponseSchema } from '@/gen/armadarr/v1/grabbing_pb'

export const stubGrabbing = (
  searchResponse: MessageInitShape<typeof SearchResponseSchema>,
  reply: (request: GrabRequest) => MessageInitShape<typeof GrabResponseSchema> = () => ({ result: { case: 'downloadId', value: 'fixture-download' } })
) => {
  const search = fn(async (_request: SearchRequest) => searchResponse)
  const grab = fn(async (request: GrabRequest) => reply(request))
  const client = createClient(
    GrabbingService,
    createRouterTransport((router) =>
      router.service(GrabbingService, {
        grab: (request) => grab(request),
        search: (request) => search(request),
      })
    )
  )
  return {
    client,
    grab,
    reset: () => {
      grab.mockClear()
      search.mockClear()
    },
    search,
  }
}
