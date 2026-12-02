const infoHash = /^urn:bt(?:ih|mh):\S+$/i

/**
 * A single-line magnet link with an `xt=urn:btih:` or `xt=urn:btmh:` parameter. The server decides the rest, so this
 * only keeps an obvious mistake, such as an HTTP link, from being sent.
 */
export const isMagnet = (value: string) => {
  const link = value.trim()
  if (/\s/.test(link) || !/^magnet:\?/i.test(link)) {
    return false
  }
  return new URLSearchParams(link.slice(link.indexOf('?') + 1)).getAll('xt').some((exact) => infoHash.test(exact))
}
