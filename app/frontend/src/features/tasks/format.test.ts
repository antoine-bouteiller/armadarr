import { expect, test } from 'vite-plus/test'

import { took, until } from './format'

const second = 1000
const minute = 60 * second
const hour = 60 * minute

test.each([
  [0, '0 s'],
  [4 * second, '4 s'],
  [4400, '4 s'],
  [59 * second, '59 s'],
  [minute, '1 min 0 s'],
  [4 * minute + 12 * second, '4 min 12 s'],
])('a run of %i ms took %s', (duration, text) => {
  expect(took(duration)).toBe(text)
})

test.each([
  [1, '1 min'],
  [30 * second, '1 min'],
  [59 * minute, '59 min'],
  [59 * minute + 1, '1 h'],
  [hour, '1 h'],
  [hour + minute, '1 h 1 min'],
  [21 * hour + 30 * minute, '21 h 30 min'],
])('%i ms until the next run reads in %s', (remaining, text) => {
  expect(until(remaining)).toBe(text)
})
