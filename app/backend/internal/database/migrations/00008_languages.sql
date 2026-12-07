-- +goose Up
ALTER TABLE movies ADD COLUMN metadata_language language NOT NULL DEFAULT 'en';
ALTER TABLE movies ALTER COLUMN metadata_language DROP DEFAULT;
ALTER TABLE series ADD COLUMN metadata_language language NOT NULL DEFAULT 'en';
ALTER TABLE series ALTER COLUMN metadata_language DROP DEFAULT;

ALTER TABLE movies DROP COLUMN language_profile_id;
ALTER TABLE series DROP COLUMN language_profile_id;
DROP TABLE language_profiles;

DELETE FROM settings WHERE key = 'subtitles.french_profile';
-- The check holds a constant of the renamed type, so it is recreated over the new one.
ALTER TABLE settings DROP CONSTRAINT settings_check;
ALTER TYPE setting_key RENAME TO setting_key_old;
CREATE TYPE setting_key AS ENUM (
  'library.naming', 'library.media_management', 'library.add_defaults', 'profiles.trash_sync',
  'library.languages', 'plex.link');
ALTER TABLE settings ALTER COLUMN key TYPE setting_key USING key::text::setting_key;
DROP TYPE setting_key_old;
ALTER TABLE settings ADD CHECK (key <> 'plex.link' OR value ~ '^v[0-9]+:');
