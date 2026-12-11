import { m } from '@/lib/paraglide/messages'

const second = 1000
const minute = 60 * second

/** How long a run lasted. */
export const took = (ms: number) => {
  const seconds = Math.round(ms / second)
  const minutes = Math.floor(seconds / 60)
  return minutes > 0 ? m.tasks_duration_minutes_seconds({ minutes, seconds: seconds % 60 }) : m.tasks_duration_seconds({ seconds })
}

/** How long until the next run, rounded up to the minute. */
export const until = (ms: number) => {
  const minutes = Math.max(1, Math.ceil(ms / minute))
  if (minutes < 60) {
    return m.tasks_duration_minutes({ minutes })
  }
  const rest = minutes % 60
  const hours = Math.floor(minutes / 60)
  return rest > 0 ? m.tasks_duration_hours_minutes({ hours, minutes: rest }) : m.tasks_duration_hours({ hours })
}
