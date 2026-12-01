import { create, toJsonString } from '@bufbuild/protobuf'
import { expect, test, vi } from 'vite-plus/test'

import { GetSessionResponseSchema, Surface } from '@/gen/armadarr/v1/session_pb'

import { load } from './+layout'

test('the root layout asks for the session once through the router fetch', async () => {
  const body = toJsonString(GetSessionResponseSchema, create(GetSessionResponseSchema, { login: 'ana@example.com', surface: Surface.PUBLIC }))
  const fetch = vi.fn<typeof globalThis.fetch>(() => Promise.resolve(new Response(body, { headers: { 'content-type': 'application/json' } })))

  const data = await load({ fetch })

  expect(data.surface).toBe(Surface.PUBLIC)
  expect(fetch).toHaveBeenCalledTimes(1)
  expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/armadarr.v1.SessionService/GetSession'), expect.anything())
})
