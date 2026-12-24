import type { Issue } from '@/gen/armadarr/v1/issues_pb'
import { languageName } from '@/lib/i18n/format'
import { m } from '@/lib/paraglide/messages'
import type { Locale } from '@/lib/paraglide/runtime'

type IssueText = Pick<Issue, 'params' | 'reason' | 'source' | 'subject'>
type Translation = (inputs: Record<string, string>, options: { locale?: Locale }) => string

const translations = {
  issue_downloads_activity_ambiguous_download: m.issue_downloads_activity_ambiguous_download,
  issue_downloads_activity_pending_removal: m.issue_downloads_activity_pending_removal,
  issue_downloads_activity_pending_removal_with_episodes: m.issue_downloads_activity_pending_removal_with_episodes,
  issue_downloads_import_ambiguous: m.issue_downloads_import_ambiguous,
  issue_downloads_import_import_failed: m.issue_downloads_import_import_failed,
  issue_downloads_import_import_file_failed: m.issue_downloads_import_import_file_failed,
  issue_downloads_import_multi_episode_file: m.issue_downloads_import_multi_episode_file,
  issue_downloads_import_not_an_upgrade: m.issue_downloads_import_not_an_upgrade,
  issue_downloads_import_transcode_failed: m.issue_downloads_import_transcode_failed,
  issue_downloads_import_unmatched_file: m.issue_downloads_import_unmatched_file,
  issue_downloads_poller_client_misconfigured: m.issue_downloads_poller_client_misconfigured,
  issue_downloads_poller_client_unreachable: m.issue_downloads_poller_client_unreachable,
  issue_grabbing_search_missing_nothing_grabbed: m.issue_grabbing_search_missing_nothing_grabbed,
  issue_grabbing_search_missing_release_pattern_timeout: m.issue_grabbing_search_missing_release_pattern_timeout,
  issue_grabbing_search_missing_unexpected_error: m.issue_grabbing_search_missing_unexpected_error,
  issue_indexers_calls_indexer_failing: m.issue_indexers_calls_indexer_failing,
  issue_indexers_calls_indexer_misconfigured: m.issue_indexers_calls_indexer_misconfigured,
  issue_indexers_prune_unexpected_error: m.issue_indexers_prune_unexpected_error,
  issue_library_refresh_episode_number_conflict: m.issue_library_refresh_episode_number_conflict,
  issue_library_refresh_metadata_unavailable: m.issue_library_refresh_metadata_unavailable,
  issue_library_refresh_no_tvdb_id: m.issue_library_refresh_no_tvdb_id,
  issue_library_refresh_tmdb_not_found: m.issue_library_refresh_tmdb_not_found,
  issue_library_refresh_tvdb_not_found: m.issue_library_refresh_tvdb_not_found,
  issue_library_refresh_unexpected_error: m.issue_library_refresh_unexpected_error,
  issue_library_refresh_unsupported_language: m.issue_library_refresh_unsupported_language,
  issue_library_remove_season_season_delete_failed: m.issue_library_remove_season_season_delete_failed,
  issue_library_scan_ambiguous: m.issue_library_scan_ambiguous,
  issue_library_scan_duplicate: m.issue_library_scan_duplicate,
  issue_library_scan_folder_unreadable: m.issue_library_scan_folder_unreadable,
  issue_library_scan_metadata_unavailable: m.issue_library_scan_metadata_unavailable,
  issue_library_scan_no_quality_profile: m.issue_library_scan_no_quality_profile,
  issue_library_scan_no_tvdb_id: m.issue_library_scan_no_tvdb_id,
  issue_library_scan_parse_timeout: m.issue_library_scan_parse_timeout,
  issue_library_scan_probe_failed: m.issue_library_scan_probe_failed,
  issue_library_scan_publication_recovery_blocked: m.issue_library_scan_publication_recovery_blocked,
  issue_library_scan_root_folder_empty: m.issue_library_scan_root_folder_empty,
  issue_library_scan_root_folder_unreadable: m.issue_library_scan_root_folder_unreadable,
  issue_library_scan_title_folder_missing: m.issue_library_scan_title_folder_missing,
  issue_library_scan_tvdb_id_duplicate: m.issue_library_scan_tvdb_id_duplicate,
  issue_library_scan_tvdb_not_found: m.issue_library_scan_tvdb_not_found,
  issue_library_scan_unexpected_error: m.issue_library_scan_unexpected_error,
  issue_library_scan_unexpected_file: m.issue_library_scan_unexpected_file,
  issue_library_scan_unmatched_file: m.issue_library_scan_unmatched_file,
  issue_library_scan_unmatched_folder: m.issue_library_scan_unmatched_folder,
  issue_library_scan_unsupported_language: m.issue_library_scan_unsupported_language,
  issue_notifications_telegram_telegram_refused: m.issue_notifications_telegram_telegram_refused,
  issue_plex_sync_plex_audio_missing: m.issue_plex_sync_plex_audio_missing,
  issue_plex_sync_plex_item_missing: m.issue_plex_sync_plex_item_missing,
  issue_plex_sync_plex_unreachable: m.issue_plex_sync_plex_unreachable,
  issue_plex_sync_plex_write_failed: m.issue_plex_sync_plex_write_failed,
  issue_plex_sync_unexpected_error: m.issue_plex_sync_unexpected_error,
  issue_plex_verify_plex_unreachable: m.issue_plex_verify_plex_unreachable,
  issue_plex_verify_unexpected_error: m.issue_plex_verify_unexpected_error,
  issue_profiles_sync_duplicate_custom_format_name: m.issue_profiles_sync_duplicate_custom_format_name,
  issue_profiles_sync_group_not_applicable: m.issue_profiles_sync_group_not_applicable,
  issue_profiles_sync_guide_unavailable: m.issue_profiles_sync_guide_unavailable,
  issue_profiles_sync_invalid_format_specifications: m.issue_profiles_sync_invalid_format_specifications,
  issue_profiles_sync_invalid_guide_profile: m.issue_profiles_sync_invalid_guide_profile,
  issue_profiles_sync_invalid_pattern: m.issue_profiles_sync_invalid_pattern,
  issue_profiles_sync_missing_pattern: m.issue_profiles_sync_missing_pattern,
  issue_profiles_sync_naming_key_missing: m.issue_profiles_sync_naming_key_missing,
  issue_profiles_sync_profile_in_use: m.issue_profiles_sync_profile_in_use,
  issue_profiles_sync_quality_size_out_of_order: m.issue_profiles_sync_quality_size_out_of_order,
  issue_profiles_sync_required_format_excluded: m.issue_profiles_sync_required_format_excluded,
  issue_profiles_sync_trash_reference_mismatch: m.issue_profiles_sync_trash_reference_mismatch,
  issue_profiles_sync_unexpected_error: m.issue_profiles_sync_unexpected_error,
  issue_profiles_sync_unknown_trash_id: m.issue_profiles_sync_unknown_trash_id,
  issue_profiles_sync_write_failed: m.issue_profiles_sync_write_failed,
  issue_rss_sync_unexpected_error: m.issue_rss_sync_unexpected_error,
  issue_subtitles_check_unverified_subtitle: m.issue_subtitles_check_unverified_subtitle,
  issue_subtitles_providers_subtitle_provider_failing: m.issue_subtitles_providers_subtitle_provider_failing,
  issue_subtitles_providers_subtitle_provider_misconfigured: m.issue_subtitles_providers_subtitle_provider_misconfigured,
  issue_subtitles_search_missing_subtitle: m.issue_subtitles_search_missing_subtitle,
  issue_subtitles_translation_subtitle_provider_failing: m.issue_subtitles_translation_subtitle_provider_failing,
  issue_transcoding_library_transcode_failed: m.issue_transcoding_library_transcode_failed,
  issue_transcoding_library_unexpected_error: m.issue_transcoding_library_unexpected_error,
}

export const issueMessage = ({ params, reason, source, subject }: IssueText, locale?: Locale): string => {
  const key = `issue_${source.replaceAll('.', '_')}_${reason}`
  if (!Object.hasOwn(translations, key)) {
    return m.issue_unknown({}, { locale })
  }
  // eslint-disable-next-line typescript/no-unsafe-type-assertion -- the key is own; the server sends each reason's params
  const translate = translations[key as keyof typeof translations] as Translation
  const { language } = params
  if (language && (reason === 'missing_subtitle' || reason === 'unverified_subtitle' || reason === 'plex_audio_missing')) {
    const name = locale === undefined ? languageName(language) : (new Intl.DisplayNames([locale], { type: 'language' }).of(language) ?? language)
    return translate({ ...params, language: name, subject }, { locale })
  }
  return translate({ ...params, subject }, { locale })
}
