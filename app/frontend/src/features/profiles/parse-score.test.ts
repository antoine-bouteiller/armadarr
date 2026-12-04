import { expect, test } from 'vite-plus/test'

import { parseScore } from './parse-score'

test('reads a whole number that fits an int32, and empty as no override', () => {
  expect(parseScore('')).toEqual({ ok: true, value: undefined })
  expect(parseScore(' -5 ')).toEqual({ ok: true, value: -5 })
  expect(parseScore('0')).toEqual({ ok: true, value: 0 })
  expect(parseScore('2147483647')).toEqual({ ok: true, value: 2_147_483_647 })
  expect(parseScore('-2147483648')).toEqual({ ok: true, value: -2_147_483_648 })
  for (const text of ['2147483648', '-2147483649', '1.5', 'abc', '+1', '1e3']) {
    expect(parseScore(text)).toEqual({ ok: false })
  }
})
