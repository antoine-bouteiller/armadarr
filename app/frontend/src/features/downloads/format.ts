import type { Duration } from '@bufbuild/protobuf/wkt'

import { fixedNumber, numberFormat } from '@/lib/i18n/format'

const units = ['B', 'KB', 'MB', 'GB', 'TB']

export const formatBytes = (bytes: bigint) => {
  let value = Number(bytes)
  let unit = 0
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000
    unit += 1
  }
  return `${unit === 0 ? value : fixedNumber(value, value < 10 ? 1 : 0)} ${units[unit]}`
}

/** Empty when the client reports no speed, so the table cell renders nothing. */
export const formatSpeed = (bytesPerSecond: bigint) => (bytesPerSecond > 0n ? `${formatBytes(bytesPerSecond)}/s` : '')

/** Connected peers, then the swarm in parentheses as qBittorrent shows them. Empty when both are zero. */
export const formatPeers = (connected: bigint, swarm: bigint) =>
  connected > 0n || swarm > 0n ? `${numberFormat().format(connected)} (${numberFormat().format(swarm)})` : ''

/** Empty when the client reports no estimate. */
export const formatEta = (eta: Duration | undefined) => {
  const seconds = Number(eta?.seconds ?? 0n)
  if (seconds <= 0) {
    return ''
  }
  if (seconds < 60) {
    return `${seconds} s`
  }
  if (seconds < 3600) {
    return `${Math.round(seconds / 60)} min`
  }
  return `${Math.floor(seconds / 3600)} h ${Math.round((seconds % 3600) / 60)} min`
}
