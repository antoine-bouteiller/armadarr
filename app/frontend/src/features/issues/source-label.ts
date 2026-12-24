import { m } from '@/lib/paraglide/messages'

// Jobs and the other sources that report issues, named for the operator.
const labels = new Map([
  ['downloads.activity', () => m.issues_source_downloads_activity()],
  ['downloads.import', () => m.issues_source_downloads_import()],
  ['downloads.poller', () => m.issues_source_downloads_poller()],
  ['grabbing.search_missing', () => m.issues_source_grabbing_search_missing()],
  ['indexers.calls', () => m.issues_source_indexers_calls()],
  ['indexers.prune', () => m.issues_source_indexers_prune()],
  ['library.refresh', () => m.issues_source_library_refresh()],
  ['library.remove_season', () => m.issues_source_library_remove_season()],
  ['library.scan', () => m.issues_source_library_scan()],
  ['notifications.telegram', () => m.issues_source_notifications_telegram()],
  ['plex.sync', () => m.issues_source_plex_sync()],
  ['plex.verify', () => m.issues_source_plex_verify()],
  ['profiles.sync', () => m.issues_source_profiles_sync()],
  ['rss.sync', () => m.issues_source_rss_sync()],
  ['subtitles.check', () => m.issues_source_subtitles_check()],
  ['subtitles.providers', () => m.issues_source_subtitles_providers()],
  ['subtitles.search', () => m.issues_source_subtitles_search()],
  ['subtitles.translation', () => m.issues_source_subtitles_translation()],
  ['transcoding.library', () => m.issues_source_transcoding_library()],
])

/** The label of a job or issue source, or its name when it has none. */
export const sourceLabel = (name: string) => labels.get(name)?.() ?? name
