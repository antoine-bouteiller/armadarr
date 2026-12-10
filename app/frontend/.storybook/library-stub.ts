import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { LibraryMediaKind, LibraryService, MovieSchema, PreviewRemoveSeasonResponseSchema, SeriesSchema } from '@/gen/armadarr/v1/library_pb'
import type {
  DeleteTitleRequest,
  Movie,
  PreviewRemoveSeasonRequest,
  RefreshTitleRequest,
  RemoveSeasonRequest,
  Series,
  UpdateMovieRequest,
  UpdateSeriesRequest,
} from '@/gen/armadarr/v1/library_pb'
import { ProfileService } from '@/gen/armadarr/v1/profiles_pb'
import type { ProfileMediaKind } from '@/gen/armadarr/v1/profiles_pb'

// The generated library and profile services over a router transport, for the library stories.
export type MovieInit = MessageInitShape<typeof MovieSchema>
export type SeriesInit = MessageInitShape<typeof SeriesSchema>

const day = 24 * 60 * 60

/** A calendar day relative to today, at UTC midnight as the server stores an air date. */
export const dayFromNow = (days: number) => ({ seconds: BigInt((Math.floor(Date.now() / 1000 / day) + days) * day) })

interface Overrides {
  /** Runs before the server deletes the title. Throwing refuses it. */
  deleteTitle?: (request: DeleteTitleRequest) => void
  /** Runs before the server lists series. Throwing fails the call. */
  listSeries?: () => void
  previewRemoveSeason?: (request: PreviewRemoveSeasonRequest) => MessageInitShape<typeof PreviewRemoveSeasonResponseSchema>
  /** Runs before the server deselects the season. Throwing refuses the removal, or reports a partial one after changing the series. */
  removeSeason?: (request: RemoveSeasonRequest) => void
  refreshTitle?: (request: RefreshTitleRequest) => void
}

interface Seed {
  movies?: readonly MovieInit[]
  /** Replaces what the server does for an RPC the story exercises. */
  overrides?: Overrides
  series?: readonly SeriesInit[]
}

const profileNames = ['HD - 1080p', 'UHD - 2160p', 'Remux - 1080p']

const notFound = () => new ConnectError('the title is not in the library', Code.NotFound)

const found = <Title extends Movie | Series>(titles: readonly Title[], id: number) => {
  const title = titles.find((candidate) => candidate.summary?.id === id)
  if (title === undefined) {
    throw notFound()
  }
  return title
}

/** `GetMovie` and `GetSeries` read the titles the RPCs and the story change. */
export const stubLibrary = ({ movies: movieSeed = [], overrides = {}, series: seriesSeed = [] }: Seed = {}) => {
  let movies: Movie[] = []
  let series: Series[] = []
  const reseed = () => {
    movies = movieSeed.map((init) => create(MovieSchema, init))
    series = seriesSeed.map((init) => create(SeriesSchema, init))
  }
  reseed()

  const listMovies = fn(async () => ({ movies: movies.flatMap((movie) => (movie.summary ? [movie.summary] : [])) }))
  const getMovie = fn(async ({ id }: { id: number }) => ({ movie: found(movies, id) }))
  const listSeries = fn(async () => {
    overrides.listSeries?.()
    return { series: series.flatMap((title) => (title.summary ? [title.summary] : [])) }
  })
  const getSeries = fn(async ({ id }: { id: number }) => ({ series: found(series, id) }))
  const updateMovie = fn(async (request: UpdateMovieRequest) => {
    const movie = found(movies, request.id)
    movie.qualityProfileId = request.qualityProfileId
    movie.minimumAvailability = request.minimumAvailability
    movie.originalLanguageOverride = request.originalLanguageOverride
    movie.originalLanguage = request.originalLanguageOverride || movie.tmdbOriginalLanguage
    return {}
  })
  const updateSeries = fn(async (request: UpdateSeriesRequest) => {
    const title = found(series, request.id)
    title.qualityProfileId = request.qualityProfileId
    title.seriesType = request.seriesType
    title.originalLanguageOverride = request.originalLanguageOverride
    title.originalLanguage = request.originalLanguageOverride || title.tmdbOriginalLanguage
    return {}
  })
  const previewRemoveSeason = fn(async (request: PreviewRemoveSeasonRequest) => {
    found(series, request.seriesId)
    return create(PreviewRemoveSeasonResponseSchema, overrides.previewRemoveSeason?.(request) ?? { previewToken: 'preview' })
  })
  const removeSeason = fn(async (request: RemoveSeasonRequest) => {
    const season = found(series, request.seriesId).seasons.find((candidate) => candidate.number === request.seasonNumber)
    if (season === undefined) {
      throw notFound()
    }
    overrides.removeSeason?.(request)
    season.selected = false
    return {}
  })
  const deleteTitle = fn(async (request: DeleteTitleRequest) => {
    const title = request.mediaKind === LibraryMediaKind.MOVIE ? found(movies, request.id) : found(series, request.id)
    if (title.path !== request.confirmedPath) {
      throw new ConnectError('the title folder changed since it was confirmed', Code.FailedPrecondition)
    }
    overrides.deleteTitle?.(request)
    movies = movies.filter((movie) => movie !== title)
    series = series.filter((candidate) => candidate !== title)
    return {}
  })
  const refreshTitle = fn(async (request: RefreshTitleRequest) => {
    overrides.refreshTitle?.(request)
    return {}
  })
  const listQualityProfiles = fn(async ({ mediaKind }: { mediaKind: ProfileMediaKind }) => ({
    profiles: profileNames.map((name, index) => ({ id: index + 1, name, titleCount: 0n, trashId: `${mediaKind}-${index}` })),
  }))

  const transport = createRouterTransport(({ service }) => {
    service(LibraryService, {
      deleteTitle,
      getMovie,
      getSeries,
      listMovies,
      listSeries,
      previewRemoveSeason,
      refreshTitle,
      removeSeason,
      updateMovie,
      updateSeries,
    })
    service(ProfileService, { listQualityProfiles })
  })

  const mocks = [
    deleteTitle,
    getMovie,
    getSeries,
    listMovies,
    listQualityProfiles,
    listSeries,
    previewRemoveSeason,
    refreshTitle,
    removeSeason,
    updateMovie,
    updateSeries,
  ]

  return {
    client: createClient(LibraryService, transport),
    deleteTitle,
    getMovie,
    getSeries,
    listMovies,
    listSeries,
    /** The titles the server holds now. A story changes them to play what happens elsewhere. */
    get movies() {
      return movies
    },
    previewRemoveSeason,
    profiles: createClient(ProfileService, transport),
    refreshTitle,
    removeSeason,
    reset() {
      reseed()
      for (const mock of mocks) {
        mock.mockClear()
      }
    },
    get series() {
      return series
    },
    updateMovie,
    updateSeries,
  }
}
