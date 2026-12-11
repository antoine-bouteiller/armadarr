import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { LibraryAvailability, LibraryMediaKind, LibrarySettingsService, RootFolderSchema, SeriesStatus } from '@/gen/armadarr/v1/library_pb'
import type { Movie, MovieSummary, Series, SeriesSummary, TitleRating } from '@/gen/armadarr/v1/library_pb'
import { RequestAdminService, RequestService, TitlePlacementSchema, TitleSeasonState, TitleViewSchema } from '@/gen/armadarr/v1/requests_pb'
import type {
  CreateApprovedRequestRequest,
  CreateRequestRequest,
  GetPlacementRequest,
  GetTitleRequest,
  TitleView,
} from '@/gen/armadarr/v1/requests_pb'

import type { stubLibrary } from './library-stub'

export type TitleViewInit = MessageInitShape<typeof TitleViewSchema>
type RootFolderInit = MessageInitShape<typeof RootFolderSchema>
type PlacementInit = MessageInitShape<typeof TitlePlacementSchema>

interface Seed {
  /** The add defaults of each kind, which a title outside the library is placed with. */
  defaults?: { movie: PlacementInit; series: PlacementInit }
  /**
   * The library the private surface reads. A title it holds answers `GetPlacement` with its id, and answers
   * `GetTitle` with what the catalog knows unless `titles` holds a fuller view of it.
   */
  library?: ReturnType<typeof stubLibrary>
  /** Runs before the server stores the request. Throwing refuses it. A story changes `titles` and the library to play the approval. */
  overrides?: {
    createApprovedRequest?: (request: CreateApprovedRequestRequest) => void | Promise<void>
    createRequest?: (request: CreateRequestRequest) => void | Promise<void>
    getTitle?: (request: GetTitleRequest) => void | Promise<void>
  }
  rootFolders?: readonly RootFolderInit[]
  /** What TMDB and the request store tell of each title. */
  titles?: readonly TitleViewInit[]
}

const rootFolderSeed: readonly RootFolderInit[] = [
  { id: 1, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/media/library/movies' },
  { id: 2, mediaKind: LibraryMediaKind.MOVIE, path: '/mnt/usb/movies' },
  { id: 3, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/media/library/series' },
  { id: 4, mediaKind: LibraryMediaKind.SERIES, path: '/mnt/usb/series' },
]

const defaultsSeed = {
  movie: { qualityProfileId: 1, rootFolderId: 1 },
  series: { qualityProfileId: 1, rootFolderId: 3 },
}

const seriesStatuses = new Map([
  [SeriesStatus.CONTINUING, 'Returning Series'],
  [SeriesStatus.ENDED, 'Ended'],
])

const movieAvailability = (movie: Movie) => {
  if (movie.file !== undefined) {
    return LibraryAvailability.AVAILABLE
  }
  return movie.summary?.missing ? LibraryAvailability.MISSING : LibraryAvailability.UPCOMING
}

const catalogFields = (summary: MovieSummary | SeriesSummary | undefined, rating: TitleRating | undefined) => ({
  name: summary?.title ?? '',
  posterPath: summary?.posterPath ?? '',
  rating: rating?.score ?? 0,
  votes: rating?.votes ?? 0,
  year: summary?.year ?? 0,
})

const movieView = (movie: Movie) =>
  create(TitleViewSchema, {
    ...catalogFields(movie.summary, movie.tmdbRating),
    availability: movieAvailability(movie),
    inLibrary: true,
    kind: LibraryMediaKind.MOVIE,
    originalLanguage: movie.originalLanguage,
    overview: movie.overview,
    runtimeMinutes: movie.runtimeMinutes,
    tmdbId: movie.tmdbId,
  })

const seasonView = (season: Series['seasons'][number]) => ({
  availability: season.selected ? season.availability : LibraryAvailability.UNSPECIFIED,
  episodeCount: season.episodes.length,
  number: season.number,
  state: season.selected ? TitleSeasonState.SELECTED : TitleSeasonState.NOT_WANTED,
})

const seriesView = (series: Series) =>
  create(TitleViewSchema, {
    ...catalogFields(series.summary, series.tmdbRating),
    availability: series.summary?.availability ?? LibraryAvailability.UNSPECIFIED,
    details: { status: seriesStatuses.get(series.summary?.status ?? SeriesStatus.UNSPECIFIED) ?? '', tvdbId: series.tvdbId },
    inLibrary: true,
    kind: LibraryMediaKind.SERIES,
    originalLanguage: series.originalLanguage,
    overview: series.overview,
    runtimeMinutes: series.runtimeMinutes,
    seasons: series.seasons.map(seasonView),
    tmdbId: series.tmdbId,
  })

const notFound = () => new ConnectError('TMDB does not know the title', Code.NotFound)

/** The request services over a router transport, answering for the titles a story seeds and the library it holds. */
export const stubRequests = ({
  defaults = defaultsSeed,
  library,
  overrides = {},
  rootFolders = rootFolderSeed,
  titles: titleSeed = [],
}: Seed = {}) => {
  let titles: TitleView[] = []
  const reseed = () => {
    titles = titleSeed.map((init) => create(TitleViewSchema, init))
  }
  reseed()

  const heldMovie = (tmdbId: number) => library?.movies.find((movie) => movie.tmdbId === tmdbId)
  const heldSeries = (tmdbId: number) => library?.series.find((series) => series.tmdbId === tmdbId)

  const getTitle = fn(async (request: GetTitleRequest) => {
    await overrides.getTitle?.(request)
    const seeded = titles.find((title) => title.kind === request.kind && title.tmdbId === request.tmdbId)
    if (seeded !== undefined) {
      return { title: seeded }
    }
    const movie = request.kind === LibraryMediaKind.MOVIE ? heldMovie(request.tmdbId) : undefined
    const series = request.kind === LibraryMediaKind.SERIES ? heldSeries(request.tmdbId) : undefined
    if (movie !== undefined) {
      return { title: movieView(movie) }
    }
    if (series !== undefined) {
      return { title: seriesView(series) }
    }
    throw notFound()
  })

  const getPlacement = fn(async (request: GetPlacementRequest) => {
    const held = request.kind === LibraryMediaKind.MOVIE ? heldMovie(request.tmdbId) : heldSeries(request.tmdbId)
    const id = held?.summary?.id
    if (id !== undefined) {
      return { placement: { case: 'libraryId' as const, value: id } }
    }
    const placement = request.kind === LibraryMediaKind.MOVIE ? defaults.movie : defaults.series
    return { placement: { case: 'defaults' as const, value: create(TitlePlacementSchema, placement) } }
  })

  const createRequest = fn(async (request: CreateRequestRequest) => {
    await overrides.createRequest?.(request)
    return { request: { kind: request.kind, seasons: request.seasons, tmdbId: request.tmdbId } }
  })

  const createApprovedRequest = fn(async (request: CreateApprovedRequestRequest) => {
    await overrides.createApprovedRequest?.(request)
    return { request: { kind: request.kind, seasons: request.seasons, tmdbId: request.tmdbId } }
  })

  const listRootFolders = fn(async () => ({ rootFolders: rootFolders.map((folder) => create(RootFolderSchema, folder)) }))

  const transport = createRouterTransport(({ service }) => {
    service(RequestService, { createRequest, getTitle })
    service(RequestAdminService, { createApprovedRequest, getPlacement })
    service(LibrarySettingsService, { listRootFolders })
  })

  const mocks = [createApprovedRequest, createRequest, getPlacement, getTitle, listRootFolders]

  return {
    admin: createClient(RequestAdminService, transport),
    createApprovedRequest,
    createRequest,
    getPlacement,
    getTitle,
    listRootFolders,
    requests: createClient(RequestService, transport),
    reset() {
      reseed()
      for (const mock of mocks) {
        mock.mockClear()
      }
    },
    settings: createClient(LibrarySettingsService, transport),
    /** The titles the server answers with. A story changes them to play what happens elsewhere. */
    get titles() {
      return titles
    },
  }
}
