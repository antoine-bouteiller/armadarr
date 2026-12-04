const minute = 60_000
const hour = 60 * minute
const day = 24 * hour

/** How long before `now` a time was, in the largest whole unit. */
export const ago = (from: Date, now = Date.now()) => {
  const elapsed = now - from.getTime()
  if (elapsed < minute) {
    return 'just now'
  }
  if (elapsed < hour) {
    return `${Math.floor(elapsed / minute)} min ago`
  }
  if (elapsed < day) {
    return `${Math.floor(elapsed / hour)} h ago`
  }
  return `${Math.floor(elapsed / day)} d ago`
}
