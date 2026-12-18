import type { Duration } from '@bufbuild/protobuf/wkt'

import { fixedNumber, numberFormat } from '@/lib/i18n/format'

export const formatCount = (count?: bigint) => (count === undefined ? '—' : numberFormat().format(count))

export const formatDuration = (elapsed?: Duration) => {
  if (elapsed === undefined) {
    return '—'
  }
  const milliseconds = Number(elapsed.seconds) * 1000 + elapsed.nanos / 1_000_000
  return milliseconds < 1000 ? `${Math.round(milliseconds)} ms` : `${fixedNumber(milliseconds / 1000, 2)} s`
}
