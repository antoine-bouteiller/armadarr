-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'profiles.sync';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'profiles.sync';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'guide_unavailable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unknown_trash_id';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'invalid_guide_profile';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'profile_in_use';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'write_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'invalid_pattern';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'duplicate_custom_format_name';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'required_format_excluded';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'group_not_applicable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'quality_size_out_of_order';

CREATE TABLE quality_definitions (
  media_kind     media_kind       NOT NULL,
  quality        quality          NOT NULL,
  min_size       double precision NOT NULL,  -- MiB per minute of runtime
  preferred_size double precision,           -- NULL: no preference
  max_size       double precision,           -- NULL: unlimited
  PRIMARY KEY (media_kind, quality)
);

CREATE TABLE quality_profiles (
  id                       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind               media_kind NOT NULL,
  name                     text       NOT NULL,
  upgrade_allowed          boolean    NOT NULL,
  items                    text       NOT NULL,  -- JSON: ordered qualities and quality groups, each allowed or not
  cutoff                   text       NOT NULL,  -- name of a quality or group in items
  min_format_score         integer    NOT NULL,
  cutoff_format_score      integer    NOT NULL,
  min_upgrade_format_score integer    NOT NULL,
  trash_id                 text       NOT NULL,
  UNIQUE (media_kind, name),
  UNIQUE (media_kind, trash_id)
);

CREATE TABLE custom_formats (
  id                integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind        media_kind NOT NULL,
  name              text       NOT NULL,
  include_in_rename boolean    NOT NULL,
  specifications    text       NOT NULL,  -- JSON: conditions on release title, source, resolution, language, …
  trash_id          text       NOT NULL,
  UNIQUE (media_kind, name),
  UNIQUE (media_kind, trash_id)
);

CREATE TABLE quality_profile_scores (
  quality_profile_id integer NOT NULL REFERENCES quality_profiles ON DELETE CASCADE,
  custom_format_id   integer NOT NULL REFERENCES custom_formats ON DELETE CASCADE,
  score              integer NOT NULL,
  PRIMARY KEY (quality_profile_id, custom_format_id)
);
CREATE INDEX ON quality_profile_scores (custom_format_id);

CREATE TABLE language_profiles (
  id        integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name      text NOT NULL UNIQUE,
  languages text NOT NULL  -- JSON: ordered wanted subtitle languages, each with its forced and hearing-impaired variant
);

CREATE TABLE trash_guide_indexes (
  media_kind    media_kind  PRIMARY KEY,
  guide_commit  text        NOT NULL,
  format        integer     NOT NULL,  -- version of the JSON shape; another version reads as no index
  entries       text        NOT NULL,  -- JSON: the guide index
  downloaded_at timestamptz NOT NULL
);

-- Counts the titles of a media kind that use a quality profile. The library migration, which
-- creates movies and series, may run after this one, so a missing table counts as no titles.
-- +goose StatementBegin
CREATE FUNCTION quality_profile_title_count(kind media_kind, profile_id integer) RETURNS bigint
LANGUAGE plpgsql STABLE AS $$
DECLARE
  relation text := CASE kind WHEN 'movie' THEN 'movies' ELSE 'series' END;
  total    bigint;
BEGIN
  IF to_regclass(relation) IS NULL THEN
    RETURN 0;
  END IF;
  EXECUTE format('SELECT count(*) FROM %I WHERE quality_profile_id = $1', relation) INTO total USING profile_id;
  RETURN total;
END;
$$;
-- +goose StatementEnd
