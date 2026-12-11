import { getSession } from '@/lib/client/api'
import { getLocale } from '@/lib/paraglide/runtime'

// The Go server serves the client as static files, so every page renders in the browser.
export const ssr = false

export const load = async ({ fetch }: { fetch: typeof globalThis.fetch }) => {
  document.documentElement.lang = getLocale()
  const { surface } = await getSession(fetch)
  return { surface }
}
