-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'indexers.prune';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'indexers.prune';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'indexers.calls';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'indexer_failing';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'indexer_misconfigured';

CREATE TYPE indexer_kind AS ENUM ('eztv', 'knaben', 'limetorrents', 'nyaa', 'yggreborn', 'torznab');
CREATE TYPE indexer_call_kind AS ENUM ('automatic_search', 'interactive_search', 'rss', 'grab', 'auth', 'test');
CREATE TYPE indexer_call_failure AS ENUM ('unreachable', 'unauthorized', 'rate_limited', 'blocked', 'invalid_response');

CREATE TABLE indexers (
  id          integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind        indexer_kind NOT NULL,
  name        text NOT NULL UNIQUE,
  enabled     boolean NOT NULL DEFAULT false,
  last_resort boolean NOT NULL DEFAULT false,
  rss         boolean NOT NULL DEFAULT true,
  settings    text NOT NULL DEFAULT '{}',
  secrets     text CHECK (secrets ~ '^v[0-9]+:'),
  CHECK (kind IN ('torznab', 'yggreborn') OR secrets IS NULL),
  CHECK (kind <> 'yggreborn' OR NOT enabled OR secrets IS NOT NULL),
  CHECK (NOT (last_resort AND rss))
);
CREATE UNIQUE INDEX indexers_builtin_kind ON indexers (kind) WHERE kind <> 'torznab';

INSERT INTO indexers (kind, name, last_resort, rss) VALUES
  ('knaben', 'Knaben', false, true),
  ('eztv', 'EZTV', false, true),
  ('nyaa', 'Nyaa.si', false, true),
  ('limetorrents', 'LimeTorrents', false, true),
  ('yggreborn', 'YggReborn', true, false);

CREATE TABLE indexer_calls (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  indexer_id   integer NOT NULL REFERENCES indexers ON DELETE CASCADE,
  occurred_at  timestamptz NOT NULL,
  kind         indexer_call_kind NOT NULL,
  query        text NOT NULL,
  failure      indexer_call_failure,
  elapsed_ms   integer CHECK (elapsed_ms >= 0),
  result_count integer CHECK (result_count >= 0),
  CHECK (elapsed_ms IS NOT NULL OR kind = 'grab')
);
CREATE INDEX ON indexer_calls (indexer_id, occurred_at);
CREATE INDEX ON indexer_calls (occurred_at);
