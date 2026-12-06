const base = 'https://image.tmdb.org/t/p/w342'

/** The browser loads posters straight from TMDB with the stored path (`docs/library/catalog.spec.md` `[KD-6]`). */
export const posterUrl = (posterPath: string) => (posterPath === '' ? undefined : `${base}${posterPath}`)
