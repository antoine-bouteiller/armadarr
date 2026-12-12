import { baseLocale, isLocale, setLocale } from '@/lib/paraglide/runtime'
import type { Locale } from '@/lib/paraglide/runtime'

export type LocalePreference = Locale | ''

export const applyLocale = (preference: LocalePreference) => {
  const locale = preference || navigator.languages.map((language) => language.split('-')[0]?.toLowerCase()).find(isLocale) || baseLocale
  void setLocale(locale, { reload: false })
  document.documentElement.lang = locale
  return locale
}
