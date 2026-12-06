import { expect, test } from 'vite-plus/test'

import { parseTitleId } from './title-id'

test('a positive integer names a title', () => {
  expect(parseTitleId('42')).toBe(42)
})

test.each(['', '0', '-1', '007', '1.5', '1e3', 'abc', '2147483648'])('%j names no title', (segment) => {
  expect(parseTitleId(segment)).toBeUndefined()
})
