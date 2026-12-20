-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'plex.sync';
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'plex.verify';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'plex.sync';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'plex.verify';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'plex_unreachable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'plex_item_missing';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'plex_write_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'plex_audio_missing';

-- The plex.link setting is unchanged: its key and sealed check exist since the settings migration.
CREATE TABLE plex_items (
  movie_id          integer     UNIQUE REFERENCES movies ON DELETE CASCADE,
  series_id         integer     UNIQUE REFERENCES series ON DELETE CASCADE,
  path              text        NOT NULL,  -- title folder at the last scan
  scanned_at        timestamptz NOT NULL,  -- last scan requested, or found without a covering section
  checked_at        timestamptz,           -- last lookup; NULL: none since the scan or plex.verify
  rating_key        text,                  -- NULL: no covering section or Plex item at checked_at
  language_override language,              -- applied override; NULL: the section default
  refresh_pending   boolean     NOT NULL DEFAULT false, -- override written, refresh not yet done
  CHECK ((movie_id IS NULL) <> (series_id IS NULL)),
  CHECK (language_override IS NULL OR rating_key IS NOT NULL),
  CHECK (NOT refresh_pending OR rating_key IS NOT NULL)
);

CREATE TABLE plex_parts (
  media_file_id   integer     PRIMARY KEY REFERENCES media_files ON DELETE CASCADE,
  path            text        NOT NULL,    -- the file as synced
  size_bytes      bigint      NOT NULL,
  modified_at     timestamptz NOT NULL,
  part_id         text,                    -- NULL: no Plex part had the file's path at checked_at
  audio_language  language,                -- applied audio language
  native_language language,                -- native language of the applied subtitle rule; NULL: foreign title
  checked_at      timestamptz NOT NULL,
  CHECK (part_id IS NOT NULL OR (audio_language IS NULL AND native_language IS NULL))
);

-- +goose Down
DROP TABLE plex_parts;
DROP TABLE plex_items;
