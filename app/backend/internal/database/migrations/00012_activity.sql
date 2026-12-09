-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'downloads.activity';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'ambiguous_download';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'pending_removal';

CREATE TYPE history_event AS ENUM (
  'grabbed', 'imported', 'download_failed', 'import_failed', 'file_deleted', 'file_renamed',
  'subtitle_downloaded', 'subtitle_upgraded', 'subtitle_translated', 'subtitle_repaired',
  'subtitle_deleted', 'subtitle_blocklisted');

CREATE TABLE history (
  id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL,
  event history_event NOT NULL,
  movie_id integer REFERENCES movies ON DELETE CASCADE,
  series_id integer REFERENCES series ON DELETE CASCADE,
  episode_id integer REFERENCES episodes ON DELETE CASCADE,
  source_title text NOT NULL,
  download_id text,
  data text NOT NULL,
  CHECK ((movie_id IS NULL) <> (series_id IS NULL)),
  CHECK (episode_id IS NULL OR series_id IS NOT NULL)
);
CREATE INDEX ON history (movie_id, occurred_at);
CREATE INDEX ON history (series_id, occurred_at);
CREATE INDEX ON history (episode_id);
CREATE INDEX ON history (download_id) WHERE download_id IS NOT NULL;
CREATE INDEX ON history (occurred_at);

CREATE TABLE release_blocklist (
  id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  movie_id integer REFERENCES movies ON DELETE CASCADE,
  series_id integer REFERENCES series ON DELETE CASCADE,
  source_title text NOT NULL,
  info_hash text,
  indexer_id integer REFERENCES indexers ON DELETE SET NULL,
  quality quality NOT NULL,
  message text NOT NULL,
  blocked_at timestamptz NOT NULL,
  alternate_hash text,
  title_fingerprint text,
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);
CREATE INDEX ON release_blocklist (movie_id);
CREATE INDEX ON release_blocklist (series_id);
CREATE INDEX ON release_blocklist (indexer_id);
CREATE INDEX ON release_blocklist (info_hash) WHERE info_hash IS NOT NULL;
CREATE INDEX ON release_blocklist (alternate_hash) WHERE alternate_hash IS NOT NULL;

-- An attribution, not a mirror of the queue. Even an inferred attribution's last
-- exact coverage is needed if the item disappears while Armadarr is offline.
CREATE TABLE activity_links (
  client_id integer NOT NULL REFERENCES download_clients ON DELETE CASCADE,
  item_id text NOT NULL,
  movie_id integer REFERENCES movies ON DELETE CASCADE,
  series_id integer REFERENCES series ON DELETE CASCADE,
  episode_ids integer[] NOT NULL,
  origin text NOT NULL CHECK (origin IN ('grabbed', 'operator', 'automatic')),
  source_title text NOT NULL,
  info_hash text NOT NULL,
  indexer_id integer REFERENCES indexers ON DELETE SET NULL,
  quality quality NOT NULL,
  linked_at timestamptz NOT NULL DEFAULT now(),
  pending boolean NOT NULL DEFAULT false,
  awaiting_observation boolean NOT NULL DEFAULT false,
  alternate_hash text,
  title_fingerprint text,
  PRIMARY KEY (client_id, item_id),
  CHECK ((movie_id IS NULL) <> (series_id IS NULL)),
  CHECK ((series_id IS NOT NULL) = (cardinality(episode_ids) > 0))
);

CREATE INDEX ON activity_links (movie_id);
CREATE INDEX ON activity_links (series_id);
CREATE INDEX ON activity_links (indexer_id);

-- +goose Down
DROP TABLE activity_links, release_blocklist, history;
DROP TYPE history_event;
DELETE FROM issues WHERE source = 'downloads.activity';
