-- +goose Up
CREATE TYPE setting_key AS ENUM (
  'library.naming', 'library.media_management', 'library.add_defaults', 'profiles.trash_sync',
  'subtitles.french_profile', 'plex.link');

CREATE TABLE settings (
  key   setting_key PRIMARY KEY,
  value text        NOT NULL,  -- JSON shaped by the key's owner, sealed for a credential key
  CHECK (key <> 'plex.link' OR value ~ '^v[0-9]+:')
);
