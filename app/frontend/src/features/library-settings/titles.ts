import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { m } from '@/lib/paraglide/messages'

/** A count of titles of a kind: "1 movie", "3 movies", "2 series". */
export const titles = (kind: LibraryMediaKind, count: number) =>
  kind === LibraryMediaKind.MOVIE ? m.library_settings_movie_count({ count }) : m.library_settings_series_count({ count })
