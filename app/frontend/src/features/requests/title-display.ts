import { availability } from '@/features/library/availability'
import { LibraryAvailability, LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import type { DiscoverTitle, TitleCrewMember, TitleView } from '@/gen/armadarr/v1/requests_pb'
import { dateTimeFormat } from '@/lib/i18n/format'
import { m } from '@/lib/paraglide/messages'

// TMDB's own words for a status or a job. One it does not list is shown as TMDB wrote it.
const statuses = new Map<string, () => string>([
  ['Canceled', () => m.title_status_canceled()],
  ['Ended', () => m.title_status_ended()],
  ['In Production', () => m.title_status_in_production()],
  ['Pilot', () => m.title_status_pilot()],
  ['Planned', () => m.title_status_planned()],
  ['Post Production', () => m.title_status_post_production()],
  ['Released', () => m.title_status_released()],
  ['Returning Series', () => m.title_status_returning_series()],
  ['Rumored', () => m.title_status_rumored()],
  ['Upcoming', () => m.library_availability_upcoming()],
])

const jobs = new Map<string, () => string>([
  ['Creator', () => m.title_job_creator()],
  ['Director', () => m.title_job_director()],
  ['Novel', () => m.title_job_novel()],
  ['Screenplay', () => m.title_job_screenplay()],
  ['Story', () => m.title_job_story()],
  ['Writer', () => m.title_job_writer()],
])

export const statusLabel = (status: string) => statuses.get(status)?.() ?? status

const jobLabel = (job: string) => jobs.get(job)?.() ?? job

/** A `YYYY-MM-DD` day from TMDB in the current locale, or the text itself when it is not one. */
export const isoDate = (value: string) => {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) {
    return value
  }
  return dateTimeFormat({ dateStyle: 'medium', timeZone: 'UTC' }).format(new Date(`${value}T00:00:00Z`))
}

export const crewEntries = (crew: readonly TitleCrewMember[]) =>
  crew.map((member) => ({ jobs: [...new Set(member.jobs)].map(jobLabel).join(', '), name: member.name }))

const seriesStatus = (status: string) => {
  if (status === 'Returning Series') {
    return m.library_series_status_continuing()
  }
  return status === 'Ended' ? m.library_series_status_ended() : statusLabel(status)
}

/** The short facts after the certification: year, runtime or series status, and genres. */
export const titleFacts = (title: Pick<TitleView, 'details' | 'genres' | 'kind' | 'runtimeMinutes' | 'year'>) => {
  const runtime = title.runtimeMinutes > 0 ? m.library_runtime_minutes({ minutes: title.runtimeMinutes }) : ''
  const facts = title.kind === LibraryMediaKind.MOVIE ? [runtime] : [seriesStatus(title.details?.status ?? ''), runtime]
  return [title.year > 0 ? String(title.year) : '', ...facts, title.genres.join(', ')].filter((fact) => fact !== '')
}

/** What the library holds of a title, or that a request waits for it. */
export const titleStatus = (title: Pick<TitleView, 'availability' | 'inLibrary' | 'requested'>) => {
  if (title.inLibrary) {
    const { label, tone } = availability(title.availability)
    return { label, tone }
  }
  return title.requested ? ({ label: m.title_requested(), tone: 'info' } as const) : undefined
}

type Badged = Pick<DiscoverTitle, 'availability' | 'inLibrary' | 'requested'>

const badgeIcons = new Map<LibraryAvailability, 'check' | 'clock'>([
  [LibraryAvailability.AVAILABLE, 'check'],
  [LibraryAvailability.UPCOMING, 'clock'],
])

/** A poster's badge: the availability of a catalog title, Requested for a waiting request, and nothing otherwise. */
export const posterBadge = (title: Badged) => {
  if (title.inLibrary) {
    const { badge, label } = availability(title.availability)
    return { icon: badgeIcons.get(title.availability) ?? 'alert', label, tone: badge }
  }
  return title.requested ? ({ icon: 'clock', label: m.title_requested(), tone: 'info' } as const) : undefined
}
