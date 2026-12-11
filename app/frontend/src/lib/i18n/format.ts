import { getLocale } from '@/lib/paraglide/runtime'

// Formatters are costly to build, so each is kept per locale and options.
const dateTimeFormats = new Map<string, Intl.DateTimeFormat>()
const numberFormats = new Map<string, Intl.NumberFormat>()
const languageNames = new Map<string, Intl.DisplayNames>()
const regionNames = new Map<string, Intl.DisplayNames>()

const memo = <Formatter>(cache: Map<string, Formatter>, key: string, create: () => Formatter) => {
  let value = cache.get(key)
  if (value === undefined) {
    value = create()
    cache.set(key, value)
  }
  return value
}

export const dateTimeFormat = (options: Intl.DateTimeFormatOptions = {}) => {
  const locale = getLocale()
  return memo(dateTimeFormats, `${locale} ${JSON.stringify(options)}`, () => new Intl.DateTimeFormat(locale, options))
}

export const numberFormat = (options: Intl.NumberFormatOptions = {}) => {
  const locale = getLocale()
  return memo(numberFormats, `${locale} ${JSON.stringify(options)}`, () => new Intl.NumberFormat(locale, options))
}

/** `value` with exactly `digits` decimals, rounded as `toFixed` rounds, without grouping. */
export const fixedNumber = (value: number, digits: number) =>
  numberFormat({ maximumFractionDigits: digits, minimumFractionDigits: digits, useGrouping: false }).format(Number(value.toFixed(digits)))

/** The name of an ISO 639 code, with or without a region, in the current locale, or the code itself when it has none. */
export const languageName = (code: string) => {
  const locale = getLocale()
  try {
    return memo(languageNames, locale, () => new Intl.DisplayNames([locale], { fallback: 'code', type: 'language' })).of(code) ?? code
  } catch {
    return code
  }
}

/** The name of an ISO 3166-1 region code in the current locale, or the code itself when it has none. */
export const regionName = (code: string) => {
  const locale = getLocale()
  try {
    return memo(regionNames, locale, () => new Intl.DisplayNames([locale], { fallback: 'code', type: 'region' })).of(code) ?? code
  } catch {
    return code
  }
}
