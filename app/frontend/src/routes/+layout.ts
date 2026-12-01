import { getSession } from '@/lib/client/api'

// The Go server serves the client as static files, so every page renders in the browser.
export const ssr = false

export const load = async ({ fetch }: { fetch: typeof globalThis.fetch }) => {
  const { surface } = await getSession(fetch)
  return { surface }
}
