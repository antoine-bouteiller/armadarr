import { LibraryAvailability, MinimumAvailability, SeriesStatus, SeriesType } from '@/gen/armadarr/v1/library_pb'
import { m } from '@/lib/paraglide/messages'

type Tone = 'check' | 'fail' | 'idle' | 'info' | 'ok' | 'wait'

interface Presentation {
  /** The poster badge's tone, which the poster card limits to four. */
  badge: 'fail' | 'info' | 'ok' | 'wait'
  label: () => string
  tone: Tone
}

const availabilities = {
  [LibraryAvailability.UNSPECIFIED]: { badge: 'info', label: () => m.library_availability_unknown(), tone: 'idle' },
  [LibraryAvailability.AVAILABLE]: { badge: 'ok', label: () => m.library_availability_available(), tone: 'ok' },
  [LibraryAvailability.PARTIAL]: { badge: 'wait', label: () => m.library_availability_partial(), tone: 'wait' },
  [LibraryAvailability.MISSING]: { badge: 'fail', label: () => m.library_availability_missing(), tone: 'fail' },
  [LibraryAvailability.UPCOMING]: { badge: 'info', label: () => m.library_availability_upcoming(), tone: 'idle' },
} satisfies Record<LibraryAvailability, Presentation>

export const availability = (value: LibraryAvailability) => {
  const { badge, label, tone } = availabilities[value]
  return { badge, label: label(), tone }
}

const seriesStatuses = {
  [SeriesStatus.UNSPECIFIED]: () => '',
  [SeriesStatus.UPCOMING]: () => m.library_availability_upcoming(),
  [SeriesStatus.CONTINUING]: () => m.library_series_status_continuing(),
  [SeriesStatus.ENDED]: () => m.library_series_status_ended(),
} satisfies Record<SeriesStatus, () => string>

export const seriesStatusLabel = (status: SeriesStatus) => seriesStatuses[status]()

export const minimumAvailabilityOptions = () => [
  { label: m.library_minimum_announced(), value: String(MinimumAvailability.ANNOUNCED) },
  { label: m.library_minimum_in_cinemas(), value: String(MinimumAvailability.IN_CINEMAS) },
  { label: m.library_minimum_released(), value: String(MinimumAvailability.RELEASED) },
]

export const seriesTypeOptions = () => [
  { label: m.library_series_type_standard(), value: String(SeriesType.STANDARD) },
  { label: m.library_series_type_daily(), value: String(SeriesType.DAILY) },
  { label: m.library_series_type_anime(), value: String(SeriesType.ANIME) },
]
