import { LibraryAvailability, MinimumAvailability, SeriesStatus, SeriesType } from '@/gen/armadarr/v1/library_pb'

type Tone = 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'

interface Presentation {
  /** The poster badge's tone, which the poster card limits to four. */
  badge: 'fail' | 'info' | 'ok' | 'wait'
  label: string
  tone: Tone
}

const availabilities = {
  [LibraryAvailability.UNSPECIFIED]: { badge: 'info', label: 'Unknown', tone: 'idle' },
  [LibraryAvailability.AVAILABLE]: { badge: 'ok', label: 'Available', tone: 'ok' },
  [LibraryAvailability.PARTIAL]: { badge: 'wait', label: 'Partial', tone: 'wait' },
  [LibraryAvailability.MISSING]: { badge: 'fail', label: 'Missing', tone: 'fail' },
  [LibraryAvailability.UPCOMING]: { badge: 'info', label: 'Upcoming', tone: 'idle' },
} satisfies Record<LibraryAvailability, Presentation>

export const availability = (value: LibraryAvailability) => availabilities[value]

const seriesStatuses = {
  [SeriesStatus.UNSPECIFIED]: '',
  [SeriesStatus.UPCOMING]: 'Upcoming',
  [SeriesStatus.CONTINUING]: 'Continuing',
  [SeriesStatus.ENDED]: 'Ended',
} satisfies Record<SeriesStatus, string>

export const seriesStatusLabel = (status: SeriesStatus) => seriesStatuses[status]

export const minimumAvailabilityOptions = [
  { label: 'Announced', value: String(MinimumAvailability.ANNOUNCED) },
  { label: 'In cinemas', value: String(MinimumAvailability.IN_CINEMAS) },
  { label: 'Released', value: String(MinimumAvailability.RELEASED) },
]

export const seriesTypeOptions = [
  { label: 'Standard', value: String(SeriesType.STANDARD) },
  { label: 'Daily', value: String(SeriesType.DAILY) },
  { label: 'Anime', value: String(SeriesType.ANIME) },
]
