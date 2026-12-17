-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'subtitles.search';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'subtitles.search';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'subtitles.providers';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'subtitles.check';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'missing_subtitle';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'unverified_subtitle';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'subtitle_provider_failing';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'subtitle_provider_misconfigured';

ALTER TYPE setting_key ADD VALUE IF NOT EXISTS 'subtitles.translation';
-- A new enum value cannot be referenced as an enum constant before commit.
ALTER TABLE settings
  DROP CONSTRAINT settings_check,
  ADD CHECK (key::text NOT IN ('plex.link', 'subtitles.translation') OR value ~ '^v[0-9]+:');

CREATE TYPE subtitle_provider_kind AS ENUM ('opensubtitlescom', 'gestdown');
CREATE TYPE subtitle_provider_call_kind AS ENUM ('automatic_search', 'interactive_search', 'download', 'auth', 'test');
CREATE TYPE subtitle_provider_call_failure AS ENUM ('unreachable', 'unauthorized', 'rate_limited', 'quota_exceeded', 'blocked', 'invalid_response');
CREATE TYPE subtitle_verdict AS ENUM ('passed', 'invalid', 'inconclusive');

CREATE TABLE subtitle_providers (
  id       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text    NOT NULL UNIQUE,
  kind     subtitle_provider_kind NOT NULL,
  enabled  boolean NOT NULL,
  priority integer NOT NULL CHECK (priority BETWEEN 1 AND 50),
  settings text    NOT NULL,
  secrets  text    CHECK (secrets ~ '^v[0-9]+:')
);

CREATE TABLE subtitle_provider_calls (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  subtitle_provider_id integer     NOT NULL REFERENCES subtitle_providers ON DELETE CASCADE,
  occurred_at          timestamptz NOT NULL,
  kind                 subtitle_provider_call_kind NOT NULL,
  query                text        NOT NULL,
  failure              subtitle_provider_call_failure,
  elapsed_ms           integer     NOT NULL CHECK (elapsed_ms >= 0),
  result_count         integer     CHECK (result_count >= 0)
);
CREATE INDEX ON subtitle_provider_calls (subtitle_provider_id, occurred_at);
CREATE INDEX ON subtitle_provider_calls (occurred_at);

-- The old schema could not attribute a provider row to a driver or upstream ID.
UPDATE subtitle_files SET origin = 'external' WHERE origin = 'provider';
ALTER TABLE subtitle_files
  ADD COLUMN provider             subtitle_provider_kind,
  ADD COLUMN provider_subtitle_id text,
  ADD COLUMN verdict              subtitle_verdict,
  ADD COLUMN device               bigint,
  ADD COLUMN inode                bigint,
  ADD CHECK ((device IS NULL) = (inode IS NULL)),
  ADD CHECK ((origin = 'provider') = (provider IS NOT NULL)),
  ADD CHECK ((provider IS NULL) = (provider_subtitle_id IS NULL));

CREATE TABLE subtitle_blocklist (
  provider             subtitle_provider_kind NOT NULL,
  provider_subtitle_id text        NOT NULL,
  movie_id             integer     REFERENCES movies ON DELETE CASCADE,
  series_id            integer     REFERENCES series ON DELETE CASCADE,
  language             language    NOT NULL,
  title                text        NOT NULL,
  blocked_at           timestamptz NOT NULL,
  PRIMARY KEY (provider, provider_subtitle_id),
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);
CREATE INDEX ON subtitle_blocklist (movie_id);
CREATE INDEX ON subtitle_blocklist (series_id);
