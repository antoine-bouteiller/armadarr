import { getSession } from '@/lib/client/api'
import { applyLocale } from '@/lib/i18n/locale'
import type { LocalePreference } from '@/lib/i18n/locale'
import { isLocale } from '@/lib/paraglide/runtime'

// The Go server serves the client as static files, so every page renders in the browser.
export const ssr = false

export const load = async ({ fetch }: { fetch: typeof globalThis.fetch }) => {
  const { locale, localeEditable, surface } = await getSession(fetch)
  const localePreference: LocalePreference = isLocale(locale) ? locale : ''
  return { locale: applyLocale(localePreference), localeEditable, localePreference, surface }
}
