import { create } from '@bufbuild/protobuf'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect'
import { fn } from 'storybook/test'

import { IssueSchema } from '@/gen/armadarr/v1/issues_pb'
import {
  GetGuideResponseSchema,
  GetSyncStatusResponseSchema,
  ProfileMediaKind,
  ProfileService,
  ProfileSyncService,
  ProfileSyncSettingsSchema,
  QualityProfileSchema,
} from '@/gen/armadarr/v1/profiles_pb'
import type { GetGuideRequest, ProfileSyncSettings, UpdateSyncSettingsRequest } from '@/gen/armadarr/v1/profiles_pb'
import { TaskSchema, TaskState } from '@/gen/armadarr/v1/tasks_pb'
import type { Task } from '@/gen/armadarr/v1/tasks_pb'

// The generated profile services over a router transport, for the profile stories.
const minute = 60_000
export const hour = 60 * minute
export const at = (offset: number) => timestampFromDate(new Date(Date.now() + offset))

const guideEntry = (trashId: string, name: string, description = '') => ({ description, name, trashId })
const optionalFormat = (trashId: string) => ({ default: false, required: false, trashId })
const defaultFormat = (trashId: string) => ({ default: true, required: false, trashId })
const requiredFormat = (trashId: string) => ({ default: true, required: true, trashId })

export type GuideInit = MessageInitShape<typeof GetGuideResponseSchema>

export const guideFixture: GuideInit = {
  guideCommit: 'c2d4e6f8a0b1',
  movie: {
    formats: [
      guideEntry('cf-br-disk', 'BR-DISK'),
      guideEntry('cf-lq', 'LQ'),
      guideEntry('cf-extras', 'Extras'),
      guideEntry('cf-10bit', '10bit'),
      guideEntry('cf-hybrid', 'Hybrid'),
      guideEntry('cf-imax', 'IMAX Enhanced'),
    ],
    groups: [
      {
        default: true,
        entry: guideEntry('grp-unwanted', '[Unwanted] Unwanted Formats'),
        formats: [requiredFormat('cf-br-disk'), requiredFormat('cf-lq'), defaultFormat('cf-extras'), optionalFormat('cf-10bit')],
        profileIds: ['movie-sqp1', 'movie-hd'],
      },
      {
        default: false,
        entry: guideEntry('grp-misc', '[Optional] Miscellaneous'),
        formats: [defaultFormat('cf-hybrid'), optionalFormat('cf-imax')],
        profileIds: ['movie-sqp1'],
      },
      {
        default: false,
        entry: guideEntry('grp-anime', '[Anime] Anime'),
        formats: [optionalFormat('cf-imax')],
        profileIds: ['movie-uhd'],
      },
    ],
    naming: {
      movie: {
        templates: {
          original: '{Original Title}',
          'plex-tmdb':
            '{Movie CleanTitle} {(Release Year)} {tmdb-{TmdbId}} - {edition-{Edition Tags}} {[MediaInfo 3D]}{[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo VideoCodec]}{-Release Group}',
          standard:
            '{Movie CleanTitle} {(Release Year)} - {{Edition Tags}} {[MediaInfo 3D]}{[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo VideoCodec]}{-Release Group}',
        },
      },
    },
    presets: [
      {
        entry: guideEntry('preset-sqp', 'SQP Streaming'),
        qualities: [
          { max: 60, min: 12.5, name: 'WEBDL-1080p', preferred: 25 },
          { max: 2000, min: 15, name: 'Bluray-1080p', preferred: 1999 },
        ],
        type: 'sqp-streaming',
      },
      {
        entry: guideEntry('preset-movie', 'Movie'),
        qualities: [{ max: 400, min: 17.1, name: 'HDTV-720p', preferred: 100 }],
        type: 'movie',
      },
    ],
    profiles: [
      guideEntry('movie-sqp1', 'SQP-1 WEB (1080p)', 'Streaming releases in 1080p'),
      guideEntry('movie-hd', 'HD Bluray + WEB', 'Bluray and web releases up to 1080p'),
      guideEntry('movie-uhd', 'UHD Bluray + WEB', 'Bluray and web releases in 2160p'),
    ],
  },
  series: {
    formats: [guideEntry('cf-amzn', 'AMZN'), guideEntry('cf-nf', 'NF'), guideEntry('cf-atvp', 'ATVP')],
    groups: [
      {
        default: true,
        entry: guideEntry('grp-streaming', '[Streaming Services] General'),
        formats: [defaultFormat('cf-amzn'), defaultFormat('cf-nf'), optionalFormat('cf-atvp')],
        profileIds: ['series-web', 'series-anime'],
      },
    ],
    naming: {
      'episodes.anime': {
        templates: {
          default:
            '{Series CleanTitleWithoutYear} {(Series Year)} - S{season:00}E{episode:00} - {absolute:000} - {Episode CleanTitle:90} {[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{MediaInfo AudioLanguages}{[MediaInfo VideoDynamicRangeType]}[{Mediainfo VideoCodec }{MediaInfo VideoBitDepth}bit]{-Release Group}',
        },
      },
      'episodes.daily': {
        templates: {
          default:
            '{Series CleanTitleWithoutYear} {(Series Year)} - {Air-Date} - {Episode CleanTitle:90} {[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo VideoCodec]}{-Release Group}',
          original: '{Original Title}',
        },
      },
      'episodes.standard': {
        templates: {
          default:
            '{Series CleanTitleWithoutYear} {(Series Year)} - S{season:00}E{episode:00} - {Episode CleanTitle:90} {[Custom Formats]}{[Quality Full]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo VideoCodec]}{-Release Group}',
          original: '{Original Title}',
          'p2p-scene':
            '{Series.CleanTitleYear}.S{season:00}E{episode:00}{.Episode.CleanTitle}{.Custom.Formats}{.Quality.Full}{.Mediainfo.AudioCodec}{.Mediainfo.AudioChannels}{.MediaInfo.VideoDynamicRangeType}{.Mediainfo.VideoCodec}{-Release Group}',
        },
      },
      season: { templates: { default: 'Season {season:00}' } },
    },
    presets: [
      {
        entry: guideEntry('preset-series', 'Series'),
        qualities: [{ max: 1000, min: 15, name: 'WEBDL-1080p', preferred: 995 }],
        type: 'series',
      },
    ],
    profiles: [guideEntry('series-web', 'WEB-1080p', 'Streaming releases'), guideEntry('series-anime', '[Anime] Remux-1080p', 'Anime remuxes')],
  },
}

export type SettingsInit = MessageInitShape<typeof ProfileSyncSettingsSchema>
type ProfileInit = MessageInitShape<typeof QualityProfileSchema>

export const syncedProfile = (id: number, trashId: string, name: string, titleCount: number, mediaKind = ProfileMediaKind.MOVIE): ProfileInit => ({
  cutoff: 'WEB 1080p',
  cutoffFormatScore: 1000,
  formats: [
    { name: 'WEB Tier 01', score: 1700, trashId: 'cf-tier-1' },
    { name: 'Hybrid', score: 0, trashId: 'cf-hybrid' },
    { name: 'BR-DISK', score: -10_000, trashId: 'cf-br-disk' },
  ],
  items: [
    { allowed: true, name: 'WEB 1080p', qualities: ['WEBDL-1080p', 'WEBRip-1080p'] },
    { allowed: true, name: 'Bluray-1080p', qualities: [] },
    { allowed: false, name: 'HDTV-720p', qualities: [] },
  ],
  mediaKind,
  minFormatScore: 10,
  minUpgradeFormatScore: 1,
  summary: { id, name, titleCount: BigInt(titleCount), trashId },
  upgradeAllowed: true,
})

export const task = (init: MessageInitShape<typeof TaskSchema> = {}): Task =>
  create(TaskSchema, {
    finishedAt: at(-20 * hour),
    name: 'profiles.sync',
    nextAt: at(4 * hour),
    startedAt: at(-20 * hour - minute),
    state: TaskState.IDLE,
    ...init,
  })

const guideError = 'GET https://codeload.github.com/TRaSH-Guides/Guides: 503 Service Unavailable'

export const guideFailure = create(IssueSchema, {
  firstSeenAt: at(-3 * minute),
  id: 7,
  params: { error: guideError },
  reason: 'guide_unavailable',
  scope: 'run',
  source: 'profiles.sync',
  subject: 'guide',
})

export interface Seed {
  guide: GuideInit | 'unavailable'
  /** How many first `GetGuide` calls answer `Unavailable`, as when they race the first download. */
  guideFailures?: number
  /** The synced profiles of each media kind. */
  profiles?: { movie?: ProfileInit[]; series?: ProfileInit[] }
  settings?: SettingsInit
  task?: () => Task
}

/** The generated profile services over a router transport. `SyncNow` starts a run that stays running. */
export const stubProfiles = ({ guide, guideFailures = 0, profiles = {}, settings = {}, task: initialTask = task }: Seed) => {
  // Titles using a profile, when they differ from the seeded count.
  const counts = new Map<string, number>()
  let guideCalls = 0
  let stored: ProfileSyncSettings = create(ProfileSyncSettingsSchema, settings)
  let current = initialTask()

  const getGuide = fn(async (_request: GetGuideRequest) => {
    guideCalls += 1
    if (guide === 'unavailable' || guideCalls <= guideFailures) {
      throw new ConnectError('the guide has not been downloaded yet', Code.Unavailable)
    }
    return create(GetGuideResponseSchema, guide)
  })
  const getSyncSettings = fn(async () => ({ settings: stored }))
  const updateSyncSettings = fn(async (request: UpdateSyncSettingsRequest) => {
    stored = request.settings ?? create(ProfileSyncSettingsSchema)
    return {}
  })
  const syncNow = fn(async () => {
    current = task({ state: TaskState.RUNNING })
    return {}
  })
  const getSyncStatus = fn(async () =>
    create(GetSyncStatusResponseSchema, { guideCommit: guide === 'unavailable' ? '' : 'c2d4e6f8a0b1', task: current })
  )
  const listQualityProfiles = fn(async ({ mediaKind }: { mediaKind: ProfileMediaKind }) => ({
    profiles: ((mediaKind === ProfileMediaKind.MOVIE ? profiles.movie : profiles.series) ?? []).map((profile) => ({
      ...profile.summary,
      titleCount: BigInt(counts.get(profile.summary?.trashId ?? '') ?? Number(profile.summary?.titleCount ?? 0n)),
    })),
  }))
  const getQualityProfile = fn(async ({ id }: { id: number }) => {
    const found = [...(profiles.movie ?? []), ...(profiles.series ?? [])].find((profile) => profile.summary?.id === id)
    if (found === undefined) {
      throw new ConnectError('quality profile not found', Code.NotFound)
    }
    return { profile: create(QualityProfileSchema, found) }
  })

  const transport = createRouterTransport(({ service }) => {
    service(ProfileService, { getQualityProfile, listQualityProfiles })
    service(ProfileSyncService, { getGuide, getSyncSettings, getSyncStatus, syncNow, updateSyncSettings })
  })

  return {
    counts,
    getGuide,
    getQualityProfile,
    getSyncStatus,
    listQualityProfiles,
    profiles: createClient(ProfileService, transport),
    reset() {
      stored = create(ProfileSyncSettingsSchema, settings)
      current = initialTask()
      counts.clear()
      guideCalls = 0
      for (const mock of [getGuide, getSyncSettings, updateSyncSettings, syncNow, getSyncStatus, listQualityProfiles, getQualityProfile]) {
        mock.mockClear()
      }
    },
    sync: createClient(ProfileSyncService, transport),
    syncNow,
    updateSyncSettings,
  }
}
