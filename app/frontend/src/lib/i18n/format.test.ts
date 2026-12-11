import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { dateTimeFormat, languageName, numberFormat } from './format'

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
