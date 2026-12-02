import { expect, test } from 'vite-plus/test'

import { formatBytes, formatEta, formatSpeed } from './format'

test('formats sizes in decimal units, with one decimal below ten', () => {
  expect(formatBytes(0n)).toBe('0 B')
  expect(formatBytes(999n)).toBe('999 B')
  expect(formatBytes(3_200_000_000n)).toBe('3.2 GB')
  expect(formatBytes(24_100_000_000n)).toBe('24 GB')
})

test('formats nothing for a zero speed or an unknown estimate, so the cell stays empty', () => {
  expect(formatSpeed(0n)).toBe('')
  expect(formatSpeed(18_400_000n)).toBe('18 MB/s')
  expect(formatEta(undefined)).toBe('')
  expect(formatEta({ $typeName: 'google.protobuf.Duration', nanos: 0, seconds: 0n })).toBe('')
})

const eta = (seconds: bigint) => formatEta({ $typeName: 'google.protobuf.Duration', nanos: 0, seconds })

test('formats an estimate in its largest fitting unit', () => {
  expect(eta(45n)).toBe('45 s')
  expect(eta(600n)).toBe('10 min')
  expect(eta(3660n)).toBe('1 h 1 min')
})
