import { create, toJsonString } from '@bufbuild/protobuf'
import { afterEach, expect, test, vi } from 'vite-plus/test'

import { GetSessionResponseSchema, Surface } from '@/gen/armadarr/v1/session_pb'

const sessionFetch = () => {
  const body = toJsonString(GetSessionResponseSchema, create(GetSessionResponseSchema, { login: 'ana@example.com', surface: Surface.PUBLIC }))
  return vi.fn<typeof globalThis.fetch>(() => Promise.resolve(new Response(body, { headers: { 'content-type': 'application/json' } })))
}

// The runtime decides at import whether it runs in a browser, so each test imports it fresh.
const browserLayout = async (languages: string[]) => {
  vi.resetModules()
  vi.stubEnv('SSR', false)
  vi.stubGlobal('window', {})
  vi.stubGlobal('navigator', { languages })
  vi.stubGlobal('document', { documentElement: { lang: 'en' } })
  return import('./+layout')
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

test('the root layout asks for the session once through the router fetch', async () => {
  const { load } = await browserLayout(['en'])
  const fetch = sessionFetch()

  const data = await load({ fetch })

  expect(data.surface).toBe(Surface.PUBLIC)
  expect(fetch).toHaveBeenCalledTimes(1)
  expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/armadarr.v1.SessionService/GetSession'), expect.anything())
})

test.each([
  [['fr-CA', 'en'], 'fr'],
  [['de', 'en-GB', 'fr'], 'en'],
  [['de'], 'en'],
])('with browser languages %j the page is in %s', async (languages, locale) => {
  const { load } = await browserLayout(languages)

  await load({ fetch: sessionFetch() })

  expect(document.documentElement.lang).toBe(locale)
})
