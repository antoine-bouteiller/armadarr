const base = 'https://image.tmdb.org/t/p/w342'
const profileBase = 'https://image.tmdb.org/t/p/w185'

/** The browser loads posters straight from TMDB with the stored path (`docs/library/catalog.spec.md` `[KD-6]`). */
export const posterUrl = (posterPath: string) => (posterPath === '' ? undefined : `${base}${posterPath}`)

/** A cast member's portrait, loaded from TMDB the same way. */
export const profileUrl = (profilePath: string) => (profilePath === '' ? undefined : `${profileBase}${profilePath}`)
