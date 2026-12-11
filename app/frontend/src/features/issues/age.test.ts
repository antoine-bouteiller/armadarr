import { afterEach, expect, test } from 'vite-plus/test'

import { setLocale } from '@/lib/paraglide/runtime'

import { ago } from './age'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const now = Date.UTC(2026, 11, 4, 12, 0, 0)
const before = (ms: number) => ago(new Date(now - ms), now)

const second = 1000
const minute = 60 * second
const hour = 60 * minute
const day = 24 * hour

test.each([
  [0, 'just now'],
  [59 * second, 'just now'],
  [minute, '1 min ago'],
  [59 * minute, '59 min ago'],
  [hour, '1 h ago'],
  [23 * hour, '23 h ago'],
  [day, '1 d ago'],
  [3 * day + 5 * hour, '3 d ago'],
])('%i ms ago reads %s', (elapsed, text) => {
  expect(before(elapsed)).toBe(text)
})

test('a time slightly ahead of the clock reads just now', () => {
  expect(before(-5 * second)).toBe('just now')
})

test('the age reads in the current locale', () => {
  void setLocale('fr', { reload: false })
  expect(before(3 * hour)).toBe('il y a 3 h')
  expect(before(second)).toBe('à l’instant')
})
