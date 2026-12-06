-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'library.scan';
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'library.refresh';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.scan';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.refresh';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.remove_season';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unmatched_folder';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'duplicate';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'root_folder_unavailable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'title_folder_missing';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'folder_unreadable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'probe_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'tvdb_not_found';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unsupported_language';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'metadata_unavailable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'no_tvdb_id';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'no_quality_profile';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'ambiguous';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unmatched_file';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'parse_timeout';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unexpected_file';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'episode_number_conflict';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'tmdb_not_found';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'season_delete_failed';

CREATE TYPE minimum_availability AS ENUM ('announced', 'in_cinemas', 'released');
CREATE TYPE series_status        AS ENUM ('upcoming', 'continuing', 'ended');
CREATE TYPE series_type          AS ENUM ('standard', 'daily', 'anime');

CREATE TABLE root_folders (
  id         integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind media_kind NOT NULL,
  path       text       NOT NULL UNIQUE
);

CREATE TABLE movies (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tmdb_id              integer     NOT NULL UNIQUE,
  imdb_id              text        UNIQUE,
  title                text        NOT NULL,
  clean_title          text        NOT NULL,  -- normalized for release-name matching
  year                 integer,
  overview             text        NOT NULL,
  poster_path          text,                  -- TMDB image path
  runtime_minutes      integer,
  original_language    language    NOT NULL,
  in_cinemas_on        date,
  digital_release_on   date,
  physical_release_on  date,
  path                 text        NOT NULL UNIQUE,
  minimum_availability minimum_availability NOT NULL,
  quality_profile_id   integer     NOT NULL REFERENCES quality_profiles,
  language_profile_id  integer     REFERENCES language_profiles ON DELETE SET NULL,
  added_at             timestamptz NOT NULL,
  refreshed_at         timestamptz           -- last metadata refresh
);
CREATE INDEX ON movies (clean_title);

CREATE TABLE movie_alternate_titles (
  movie_id    integer NOT NULL REFERENCES movies ON DELETE CASCADE,
  clean_title text NOT NULL,
  title       text NOT NULL,
  PRIMARY KEY (movie_id, clean_title)
);
CREATE INDEX ON movie_alternate_titles (clean_title);

CREATE TABLE series (
  id                  integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tmdb_id             integer     NOT NULL UNIQUE,
  tvdb_id             integer     NOT NULL UNIQUE,
  imdb_id             text        UNIQUE,
  title               text        NOT NULL,
  clean_title         text        NOT NULL,
  year                integer,
  overview            text        NOT NULL,
  poster_path         text,
  runtime_minutes     integer,
  original_language   language    NOT NULL,
  status              series_status NOT NULL,
  series_type         series_type NOT NULL,
  path                text        NOT NULL UNIQUE,
  season_folder       boolean     NOT NULL,
  quality_profile_id  integer     NOT NULL REFERENCES quality_profiles,
  language_profile_id integer     REFERENCES language_profiles ON DELETE SET NULL,
  added_at            timestamptz NOT NULL,
  refreshed_at        timestamptz
);
CREATE INDEX ON series (clean_title);

CREATE TABLE series_alternate_titles (
  series_id     integer NOT NULL REFERENCES series ON DELETE CASCADE,
  clean_title   text    NOT NULL,
  title         text    NOT NULL,
  season_number integer,  -- set when the title names only this season
  PRIMARY KEY (series_id, clean_title)
);
CREATE INDEX ON series_alternate_titles (clean_title);

CREATE TABLE seasons (
  series_id     integer NOT NULL REFERENCES series ON DELETE CASCADE,
  season_number integer NOT NULL CHECK (season_number >= 0),  -- 0 holds specials
  selected      boolean NOT NULL,
  PRIMARY KEY (series_id, season_number)
);

CREATE TABLE media_files (
  id               integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  movie_id         integer     UNIQUE REFERENCES movies ON DELETE CASCADE,
  series_id        integer     REFERENCES series ON DELETE CASCADE,
  path             text        NOT NULL UNIQUE,
  size_bytes       bigint      NOT NULL,
  modified_at      timestamptz NOT NULL,
  quality          quality     NOT NULL,
  quality_revision integer     NOT NULL CHECK (quality_revision >= 1),  -- 2 and above: proper or repack
  release_group    text,
  edition          text,
  scene_name       text,       -- release name the file was imported from
  media_info       text,       -- normalized probe snapshot; NULL when unavailable
  added_at         timestamptz NOT NULL,
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);

CREATE TABLE episodes (
  id                    integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  series_id             integer     NOT NULL,
  season_number         integer     NOT NULL,
  episode_number        integer     NOT NULL,
  absolute_number       integer,
  scene_season_number   integer,
  scene_episode_number  integer,
  scene_absolute_number integer,
  tvdb_id               integer     NOT NULL UNIQUE,
  title                 text        NOT NULL,
  overview              text        NOT NULL,
  aired_at              timestamptz,
  runtime_minutes       integer,
  media_file_id         integer     REFERENCES media_files ON DELETE SET NULL,
  FOREIGN KEY (series_id, season_number) REFERENCES seasons ON DELETE CASCADE,
  UNIQUE (series_id, season_number, episode_number)
);
CREATE INDEX ON episodes (series_id, scene_season_number, scene_episode_number);

CREATE TYPE subtitle_origin AS ENUM ('provider', 'translated', 'extracted', 'external');

CREATE TABLE subtitle_files (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_file_id        integer     NOT NULL REFERENCES media_files ON DELETE CASCADE,
  path                 text        NOT NULL UNIQUE,
  language             language    NOT NULL,
  forced               boolean     NOT NULL,
  hearing_impaired     boolean     NOT NULL,
  origin               subtitle_origin NOT NULL,
  size_bytes           bigint      NOT NULL,  -- stat at the last library scan
  modified_at          timestamptz NOT NULL,
  added_at             timestamptz NOT NULL
);

CREATE TABLE transcode_scans (
  media_file_id     integer     PRIMARY KEY REFERENCES media_files ON DELETE CASCADE,
  scan_version      integer     NOT NULL,
  original_language language    NOT NULL,
  scanned_at        timestamptz NOT NULL
);

CREATE INDEX ON movies (quality_profile_id);
CREATE INDEX ON movies (language_profile_id);
CREATE INDEX ON series (quality_profile_id);
CREATE INDEX ON series (language_profile_id);
CREATE INDEX ON media_files (series_id);
CREATE INDEX ON episodes (media_file_id);
CREATE INDEX ON subtitle_files (media_file_id);
