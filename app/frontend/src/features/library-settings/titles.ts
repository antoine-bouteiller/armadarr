import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'

/** A count of titles of a kind: "1 movie", "3 movies", "2 series". */
export const titles = (kind: LibraryMediaKind, count: number) => {
  if (kind === LibraryMediaKind.MOVIE) {
    return `${count} ${count === 1 ? 'movie' : 'movies'}`
  }
  return `${count} series`
}
