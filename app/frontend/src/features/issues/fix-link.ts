import { mediaHref, parseTitleId } from '@/features/library/title-id'
import type { Issue } from '@/gen/armadarr/v1/issues_pb'
import { LibraryMediaKind } from '@/gen/armadarr/v1/library_pb'
import { m } from '@/lib/paraglide/messages'

interface FixLink {
  href: `/${string}`
  label: string
}

type Subject = Pick<Issue, 'reason' | 'scope' | 'source'> & Partial<Pick<Issue, 'params'>>

const subtitleFile = ({ params, scope }: Subject) => {
  const title = /^(?<kind>movie|series)\/[1-9]\d*$/.exec(scope)
  const tmdb = parseTitleId(params?.['tmdb_id'] ?? '')
  const media = parseTitleId(params?.['media_file_id'] ?? '')
  if (!title || !tmdb || !media) {
    return undefined
  }
  const kind = title.groups?.['kind'] === 'movie' ? LibraryMediaKind.MOVIE : LibraryMediaKind.SERIES
  return { href: mediaHref(kind, tmdb, media), label: m.issues_fix_open_file() }
}

// Keyed by source, or by `source/reason` to give one reason its own link. The spec that owns a source adds its entries.
const fixLinks = new Map<string, (issue: Subject) => FixLink | undefined>([
  ['downloads.import', ({ scope }) => ({ href: `/downloads?focus=${encodeURIComponent(scope)}`, label: m.issues_fix_open_download() })],
  ['downloads.poller', ({ scope }) => ({ href: `/settings/download-clients?edit=${encodeURIComponent(scope)}`, label: m.issues_fix_edit_client() })],
  ['indexers.calls', ({ scope }) => ({ href: `/settings/indexers?focus=${encodeURIComponent(scope)}`, label: m.issues_fix_open_indexer() })],
  ['profiles.sync', () => ({ href: '/settings/profiles', label: m.issues_fix_open_profiles() })],
  ['subtitles.check/unverified_subtitle', subtitleFile],
  [
    'subtitles.providers',
    ({ scope }) => {
      const id = /^provider\/(?<id>[1-9]\d*)$/.exec(scope)?.groups?.['id']
      return id === undefined ? undefined : { href: `/settings/subtitles?focus=${id}`, label: m.issues_fix_open_provider() }
    },
  ],
  ['subtitles.search/missing_subtitle', subtitleFile],
  [
    'subtitles.translation',
    ({ scope }) => {
      const kind = /^provider\/(?<kind>gemini|google_translate)$/.exec(scope)?.groups?.['kind']
      return kind === undefined ? undefined : { href: `/settings/subtitles?focus=${kind}`, label: m.issues_fix_open_provider() }
    },
  ],
])

/** Where the operator fixes an issue, or nothing when its source has no entry. */
export const fixLink = (issue: Subject) => (fixLinks.get(`${issue.source}/${issue.reason}`) ?? fixLinks.get(issue.source))?.(issue)
