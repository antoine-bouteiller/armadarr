import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { dateTimeFormat, fixedNumber, languageName, numberFormat, regionName } from './format'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const marchFirst = new Date(Date.UTC(2024, 2, 1))

test('formatters follow the current locale', () => {
  expect(dateTimeFormat({ dateStyle: 'medium', timeZone: 'UTC' }).format(marchFirst)).toBe('Mar 1, 2024')
  expect(numberFormat().format(1234)).toBe('1,234')
  expect(languageName('en')).toBe('English')

  void setLocale('fr', { reload: false })

  expect(dateTimeFormat({ dateStyle: 'medium', timeZone: 'UTC' }).format(marchFirst)).toBe('1 mars 2024')
  expect(numberFormat().format(1234)).toBe('1\u202F234')
  expect(languageName('en')).toBe('anglais')
})

test('languageName returns a code it cannot name', () => {
  expect(languageName('zz')).toBe('zz')
  expect(languageName('not a code')).toBe('not a code')
})

test('fixedNumber rounds as toFixed does and writes the locale decimal separator', () => {
  expect(fixedNumber(1.15, 1)).toBe('1.1')
  expect(fixedNumber(1.005, 2)).toBe('1.00')
  expect(fixedNumber(12_345.6, 0)).toBe('12346')

  void setLocale('fr', { reload: false })

  expect(fixedNumber(1.15, 1)).toBe('1,1')
})

test('regionName names a country in the current locale and returns a code it cannot name', () => {
  expect(regionName('US')).toBe('United States')
  expect(regionName('not a code')).toBe('not a code')

  void setLocale('fr', { reload: false })

  expect(regionName('US')).toBe('États-Unis')
})
