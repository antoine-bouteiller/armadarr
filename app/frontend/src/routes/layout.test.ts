import { create, toJsonString } from '@bufbuild/protobuf'
import { afterEach, expect, test, vi } from 'vite-plus/test'

import { GetSessionResponseSchema, Surface } from '@/gen/armadarr/v1/session_pb'

const sessionFetch = (locale = '') => {
  const body = toJsonString(
    GetSessionResponseSchema,
    create(GetSessionResponseSchema, { locale, localeEditable: true, login: 'ana@example.com', surface: Surface.PUBLIC })
  )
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
  ['en', ['fr-CA'], 'en'],
  ['fr', ['en'], 'fr'],
  ['', ['fr-CA', 'en'], 'fr'],
  ['', ['de', 'en-GB', 'fr'], 'en'],
  ['', ['de'], 'en'],
])('with saved locale %j and browser languages %j the page is in %s', async (saved, languages, locale) => {
  const { load } = await browserLayout(languages)
  const { m: messages } = await import('@/lib/paraglide/messages')

  await load({ fetch: sessionFetch(saved) })

  expect(document.documentElement.lang).toBe(locale)
  expect(messages.nav_discover()).toBe(messages.nav_discover({}, { locale: locale === 'fr' ? 'fr' : 'en' }))
})
