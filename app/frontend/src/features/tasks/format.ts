const second = 1000
const minute = 60 * second

/** How long a run lasted. */
export const took = (ms: number) => {
  const seconds = Math.round(ms / second)
  const minutes = Math.floor(seconds / 60)
  return minutes > 0 ? `${minutes} min ${seconds % 60} s` : `${seconds} s`
}

/** How long until the next run, rounded up to the minute. */
export const until = (ms: number) => {
  const minutes = Math.max(1, Math.ceil(ms / minute))
  if (minutes < 60) {
    return `${minutes} min`
  }
  const rest = minutes % 60
  return `${Math.floor(minutes / 60)} h${rest > 0 ? ` ${rest} min` : ''}`
}
