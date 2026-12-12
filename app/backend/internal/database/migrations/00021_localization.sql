-- +goose Up
CREATE TABLE movie_overviews (
  movie_id integer          NOT NULL REFERENCES movies ON DELETE CASCADE,
  locale   interface_locale NOT NULL,
  overview text             NOT NULL,  -- '' when TMDB has none in this locale
  PRIMARY KEY (movie_id, locale)
);

CREATE TABLE series_overviews (
  series_id integer          NOT NULL REFERENCES series ON DELETE CASCADE,
  locale    interface_locale NOT NULL,
  overview  text             NOT NULL,
  PRIMARY KEY (series_id, locale)
);

-- Rebuilt rather than extended so reasons no producer writes any more are dropped. Issues are
-- cleared first: their rows predate params and may hold a dropped reason.
DELETE FROM issues;
DROP TRIGGER renew_import_issue_id ON issues;
CREATE TYPE issue_reason_next AS ENUM (
  'unexpected_error', 'client_unreachable', 'client_misconfigured', 'guide_unavailable',
  'unknown_trash_id', 'invalid_guide_profile', 'profile_in_use', 'write_failed', 'invalid_pattern',
  'duplicate_custom_format_name', 'required_format_excluded', 'group_not_applicable',
  'quality_size_out_of_order', 'unmatched_folder', 'duplicate', 'title_folder_missing',
  'folder_unreadable', 'probe_failed', 'tvdb_not_found', 'unsupported_language',
  'metadata_unavailable', 'no_tvdb_id', 'no_quality_profile', 'ambiguous', 'unmatched_file',
  'parse_timeout', 'unexpected_file', 'episode_number_conflict', 'tmdb_not_found',
  'season_delete_failed', 'indexer_failing', 'indexer_misconfigured', 'ambiguous_download',
  'pending_removal', 'release_pattern_timeout', 'naming_key_missing', 'transcode_failed',
  'import_failed', 'not_an_upgrade', 'multi_episode_file', 'root_folder_unreadable',
  'root_folder_empty', 'tvdb_id_duplicate', 'publication_recovery_blocked',
  'pending_removal_with_episodes', 'import_file_failed', 'trash_reference_mismatch',
  'missing_pattern', 'invalid_format_specifications'
);
ALTER TABLE issues ALTER COLUMN reason TYPE issue_reason_next USING reason::text::issue_reason_next;
DROP TYPE issue_reason;
ALTER TYPE issue_reason_next RENAME TO issue_reason;
CREATE TRIGGER renew_import_issue_id BEFORE UPDATE OF reason ON issues
FOR EACH ROW WHEN (OLD.source::text = 'downloads.import' AND OLD.reason IS DISTINCT FROM NEW.reason)
EXECUTE FUNCTION renew_import_issue_id();
ALTER TABLE issues DROP COLUMN message;
ALTER TABLE issues ADD COLUMN params jsonb NOT NULL DEFAULT '{}';  -- string values only

-- +goose Down
ALTER TABLE issues DROP COLUMN params;
ALTER TABLE issues ADD COLUMN message text NOT NULL DEFAULT '';
DELETE FROM issues;
DROP TRIGGER renew_import_issue_id ON issues;
CREATE TYPE issue_reason_next AS ENUM (
  'unexpected_error', 'client_unreachable', 'client_misconfigured', 'guide_unavailable',
  'unknown_trash_id', 'invalid_guide_profile', 'profile_in_use', 'write_failed', 'invalid_pattern',
  'duplicate_custom_format_name', 'required_format_excluded', 'group_not_applicable',
  'quality_size_out_of_order', 'unmatched_folder', 'duplicate', 'root_folder_unavailable',
  'title_folder_missing', 'folder_unreadable', 'probe_failed', 'tvdb_not_found',
  'unsupported_language', 'metadata_unavailable', 'no_tvdb_id', 'no_quality_profile', 'ambiguous',
  'unmatched_file', 'parse_timeout', 'unexpected_file', 'episode_number_conflict', 'tmdb_not_found',
  'season_delete_failed', 'indexer_failing', 'indexer_misconfigured', 'ambiguous_download',
  'pending_removal', 'release_pattern_timeout', 'naming_key_missing', 'transcode_failed',
  'import_failed', 'not_an_upgrade', 'multi_episode_file'
);
ALTER TABLE issues ALTER COLUMN reason TYPE issue_reason_next USING reason::text::issue_reason_next;
DROP TYPE issue_reason;
ALTER TYPE issue_reason_next RENAME TO issue_reason;
CREATE TRIGGER renew_import_issue_id BEFORE UPDATE OF reason ON issues
FOR EACH ROW WHEN (OLD.source::text = 'downloads.import' AND OLD.reason IS DISTINCT FROM NEW.reason)
EXECUTE FUNCTION renew_import_issue_id();
DROP TABLE series_overviews;
DROP TABLE movie_overviews;
