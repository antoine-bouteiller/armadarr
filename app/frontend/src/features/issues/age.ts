import { m } from '@/lib/paraglide/messages'

const minute = 60_000
const hour = 60 * minute
const day = 24 * hour

/** How long before `now` a time was, in the largest whole unit. */
export const ago = (from: Date, now = Date.now()) => {
  const elapsed = now - from.getTime()
  if (elapsed < minute) {
    return m.issues_age_just_now()
  }
  if (elapsed < hour) {
    return m.issues_age_minutes({ minutes: Math.floor(elapsed / minute) })
  }
  if (elapsed < day) {
    return m.issues_age_hours({ hours: Math.floor(elapsed / hour) })
  }
  return m.issues_age_days({ days: Math.floor(elapsed / day) })
}
