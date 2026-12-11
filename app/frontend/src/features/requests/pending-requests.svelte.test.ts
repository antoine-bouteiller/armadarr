import { create } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { expect, test } from 'vite-plus/test'

import { AdminMediaRequestSchema, RequestAdminService, RequestStatus } from '@/gen/armadarr/v1/requests_pb'

import { PendingRequests } from './pending-requests.svelte'

const admin = (answer: () => RequestStatus[]) =>
  createClient(
    RequestAdminService,
    createRouterTransport(({ service }) => {
      service(RequestAdminService, {
        listRequests: () => ({
          requests: answer().map((status, id) => create(AdminMediaRequestSchema, { request: { id: id + 1, status } })),
        }),
      })
    })
  )

test('the count is the requests that wait, and unknown until they are read', async () => {
  const pending = new PendingRequests(admin(() => [RequestStatus.PENDING, RequestStatus.APPROVED, RequestStatus.PENDING, RequestStatus.DECLINED]))
  expect(pending.count).toBeUndefined()

  await pending.load()

  expect(pending.count).toBe(2)
})

test('a read that fails keeps the count it had', async () => {
  let failing = false
  const client = createClient(
    RequestAdminService,
    createRouterTransport(({ service }) => {
      service(RequestAdminService, {
        listRequests: () => {
          if (failing) {
            throw new ConnectError('down', Code.Unavailable)
          }
          return { requests: [create(AdminMediaRequestSchema, { request: { id: 1, status: RequestStatus.PENDING } })] }
        },
      })
    })
  )
  const pending = new PendingRequests(client)
  await pending.load()
  failing = true

  await pending.load()

  expect(pending.count).toBe(1)
})

test('a count published by Requests beats an older layout read', async () => {
  const gate = Promise.withResolvers<void>()
  const pending = new PendingRequests(
    createClient(
      RequestAdminService,
      createRouterTransport(({ service }) => {
        service(RequestAdminService, {
          listRequests: async () => {
            await gate.promise
            return { requests: [{ request: { id: 1, status: RequestStatus.PENDING } }] }
          },
        })
      })
    )
  )
  const read = pending.load()
  pending.count = 0
  gate.resolve()
  await read
  expect(pending.count).toBe(0)
})
