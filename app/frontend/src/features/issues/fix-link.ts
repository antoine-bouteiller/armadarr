import type { Issue } from '@/gen/armadarr/v1/issues_pb'
import { m } from '@/lib/paraglide/messages'

interface FixLink {
  href: `/${string}`
  label: string
}

type Subject = Pick<Issue, 'reason' | 'scope' | 'source'>

// Keyed by source, or by `source/reason` to give one reason its own link. The spec that owns a source adds its entries.
const fixLinks = new Map<string, (issue: Subject) => FixLink>([
  ['downloads.import', ({ scope }) => ({ href: `/downloads?focus=${encodeURIComponent(scope)}`, label: m.issues_fix_open_download() })],
  ['downloads.poller', ({ scope }) => ({ href: `/settings/download-clients?edit=${encodeURIComponent(scope)}`, label: m.issues_fix_edit_client() })],
  ['indexers.calls', ({ scope }) => ({ href: `/indexers?focus=${encodeURIComponent(scope)}`, label: m.issues_fix_open_indexer() })],
  ['profiles.sync', () => ({ href: '/settings/profiles', label: m.issues_fix_open_profiles() })],
])

/** Where the operator fixes an issue, or nothing when its source has no entry. */
export const fixLink = (issue: Subject) => (fixLinks.get(`${issue.source}/${issue.reason}`) ?? fixLinks.get(issue.source))?.(issue)
