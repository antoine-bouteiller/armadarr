-- name: PersistAliases :exec
-- Update only an existing attribution. Unmanaged items contribute presence, not ownership.
UPDATE activity_links l SET alternate_hash = observed.alias
FROM (SELECT unnest(sqlc.arg(keys)::text[]) AS key, unnest(sqlc.arg(aliases)::text[]) AS alias) observed
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = observed.key AND l.alternate_hash IS DISTINCT FROM observed.alias;

-- name: DecisionIssueExists :one
SELECT EXISTS (
  SELECT FROM issues WHERE id = sqlc.arg(issue_id)::integer AND source = 'downloads.activity'
    AND scope = sqlc.arg(scope)::text AND subject = sqlc.arg(subject)::text
    AND reason = ANY(sqlc.arg(reasons)::text[]::issue_reason[])
);

-- name: RefreshAmbiguityDecisions :exec
WITH matching AS (
  SELECT i.id, i.reason = 'ambiguous_download' AND i.params = jsonb_build_object('name', incoming.name) AS continuing
  FROM issues i
  JOIN (SELECT unnest(sqlc.arg(subjects)::text[]) AS subject, unnest(sqlc.arg(names)::text[]) AS name) incoming
    ON i.subject = incoming.subject
  WHERE i.source = 'downloads.activity' AND i.scope = sqlc.arg(scope)::text
), retired AS (
  DELETE FROM issues i USING matching m WHERE i.id = m.id AND NOT m.continuing
)
UPDATE issues i SET id = DEFAULT FROM matching m WHERE i.id = m.id AND m.continuing;

-- name: RetireDecisionIssues :exec
DELETE FROM issues WHERE source = 'downloads.activity' AND scope = sqlc.arg(scope)::text AND subject = ANY(sqlc.arg(subjects)::text[]);

-- name: PendingIssues :many
SELECT l.item_id, l.source_title, c.name AS client_name, coalesce(m.title, s.title) AS title,
       coalesce(m.year, s.year, 0) AS year,
       (CASE WHEN l.series_id IS NULL THEN 'movie' ELSE 'series' END)::text AS kind, ARRAY(
         SELECT ARRAY[e.season_number, e.episode_number] FROM episodes e
         WHERE e.series_id = l.series_id AND e.id = ANY(l.episode_ids)
         ORDER BY e.season_number, e.episode_number
       )::integer[] AS episodes
FROM activity_links l
JOIN download_clients c ON c.id = l.client_id
LEFT JOIN movies m ON m.id = l.movie_id
LEFT JOIN series s ON s.id = l.series_id
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.pending;

-- name: IsBlocked :one
SELECT EXISTS (SELECT FROM release_blocklist
  WHERE (movie_id = nullif(sqlc.arg(movie_id)::integer, 0) OR series_id = nullif(sqlc.arg(series_id)::integer, 0))
    AND (info_hash = ANY(sqlc.arg(hashes)::text[]) OR alternate_hash = ANY(sqlc.arg(hashes)::text[])
      OR (cardinality(sqlc.arg(hashes)::text[]) = 0 AND title_fingerprint = sqlc.arg(title_fingerprint)::text
        AND indexer_id = sqlc.arg(indexer_id)::integer)));

-- name: RecordInspection :execrows
UPDATE activity_links l SET inspected_episode_ids = ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id
    AND (id = ANY(sqlc.arg(matched)::integer[]) OR (NOT sqlc.arg(conclusive)::boolean AND id = ANY(COALESCE(l.inspected_episode_ids, l.episode_ids))))
  ORDER BY id
)
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND l.series_id IS NOT NULL
  AND (SELECT count(*) FROM episodes WHERE series_id = l.series_id AND id = ANY(sqlc.arg(matched)::integer[])) = cardinality(sqlc.arg(matched)::integer[]);

-- name: ImportCredited :one
SELECT EXISTS (
  SELECT FROM history h WHERE h.download_id IN (l.item_id, l.alternate_hash) AND h.event = 'imported'
    AND h.occurred_at >= l.linked_at AND h.data::jsonb->>'client_id' = l.client_id::text
    AND ((h.movie_id = l.movie_id AND h.episode_id IS NULL) OR (h.series_id = l.series_id AND h.episode_id = episode.id))
) AS credited
FROM activity_links l CROSS JOIN (SELECT sqlc.arg(episode_id)::integer AS id) episode
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND ((l.movie_id = sqlc.arg(movie_id)::integer AND sqlc.arg(series_id)::integer = 0 AND sqlc.arg(episode_id)::integer = 0)
    OR (l.series_id = sqlc.arg(series_id)::integer AND sqlc.arg(movie_id)::integer = 0
      AND EXISTS (SELECT FROM episodes e WHERE e.series_id = l.series_id AND e.id = sqlc.arg(episode_id)::integer)));

-- name: LockImportCredited :one
SELECT EXISTS (
  SELECT FROM history h WHERE h.download_id IN (l.item_id, l.alternate_hash) AND h.event = 'imported'
    AND h.occurred_at >= l.linked_at AND h.data::jsonb->>'client_id' = l.client_id::text
    AND ((h.movie_id = l.movie_id AND h.episode_id IS NULL) OR (h.series_id = l.series_id AND h.episode_id = episode.id))
) AS credited
FROM activity_links l CROSS JOIN (SELECT sqlc.arg(episode_id)::integer AS id) episode
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND ((l.movie_id = sqlc.arg(movie_id)::integer AND sqlc.arg(series_id)::integer = 0 AND sqlc.arg(episode_id)::integer = 0)
    OR (l.series_id = sqlc.arg(series_id)::integer AND sqlc.arg(movie_id)::integer = 0
      AND EXISTS (SELECT FROM episodes e WHERE e.series_id = l.series_id AND e.id = sqlc.arg(episode_id)::integer)))
FOR UPDATE OF l;

-- name: RecordImport :one
INSERT INTO history (occurred_at, event, movie_id, series_id, episode_id, source_title, download_id, data)
SELECT now(), 'imported', l.movie_id, l.series_id, nullif(sqlc.arg(episode_id)::integer, 0), l.source_title, l.item_id,
       json_build_object('client_id', l.client_id)::text
FROM activity_links l
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND ((l.movie_id = sqlc.arg(movie_id)::integer AND sqlc.arg(series_id)::integer = 0 AND sqlc.arg(episode_id)::integer = 0)
    OR (l.series_id = sqlc.arg(series_id)::integer AND sqlc.arg(movie_id)::integer = 0
      AND EXISTS (SELECT FROM episodes e WHERE e.series_id = l.series_id AND e.id = sqlc.arg(episode_id)::integer)))
RETURNING id;

-- name: ClearImportFailure :exec
DELETE FROM issues WHERE source = 'downloads.import' AND scope = sqlc.arg(scope)::text AND subject = sqlc.arg(subject)::text
  AND reason IN ('import_failed', 'import_file_failed', 'transcode_failed');

-- name: CurrentImport :one
SELECT l.client_id FROM activity_links l
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation;

-- name: ImportIssues :many
SELECT id, subject, reason, params FROM issues WHERE source = 'downloads.import' AND scope = sqlc.arg(scope)::text ORDER BY subject;

-- name: ImportAssignments :many
SELECT a.file, coalesce(l.movie_id, 0)::integer AS movie_id, coalesce(l.series_id, 0)::integer AS series_id,
       coalesce(a.episode_id, 0)::integer AS episode_id
FROM activity_links l LEFT JOIN import_assignments a USING (client_id, item_id)
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation;

-- name: AssignImportFile :execrows
INSERT INTO import_assignments (client_id, item_id, file, episode_id)
SELECT l.client_id, l.item_id, i.subject, nullif(sqlc.arg(episode_id)::integer, 0)
FROM activity_links l JOIN issues i ON i.scope = sqlc.arg(scope)::text
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND ((l.movie_id = sqlc.arg(movie_id)::integer AND sqlc.arg(series_id)::integer = 0 AND sqlc.arg(episode_id)::integer = 0)
    OR (l.series_id = sqlc.arg(series_id)::integer AND sqlc.arg(movie_id)::integer = 0
      AND EXISTS (SELECT FROM episodes e WHERE e.series_id = l.series_id AND e.id = sqlc.arg(episode_id)::integer)))
  AND i.source = 'downloads.import' AND i.id = sqlc.arg(issue_id)::integer AND i.subject = sqlc.arg(file)::text
  AND i.reason IN ('unmatched_file', 'ambiguous')
ON CONFLICT (client_id, item_id, file) DO UPDATE SET episode_id = excluded.episode_id
WHERE import_assignments.episode_id IS NOT DISTINCT FROM excluded.episode_id;

-- name: RetryImportFile :one
SELECT i.subject FROM activity_links l JOIN issues i ON i.scope = sqlc.arg(scope)::text
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND i.source = 'downloads.import' AND i.id = sqlc.arg(issue_id)::integer AND i.reason IN ('transcode_failed', 'import_failed', 'import_file_failed');

-- name: DeleteLinks :exec
DELETE FROM activity_links WHERE client_id = sqlc.arg(client_id)::integer AND item_id = ANY(sqlc.arg(item_ids)::text[]);

-- name: ResumeLinks :exec
UPDATE activity_links SET pending = false, awaiting_observation = false
WHERE client_id = sqlc.arg(client_id)::integer AND item_id = ANY(sqlc.arg(item_ids)::text[]);

-- name: UpdatePrediction :exec
UPDATE activity_links SET episode_ids = sqlc.arg(episode_ids)::integer[]
WHERE client_id = sqlc.arg(client_id)::integer AND item_id = sqlc.arg(item_id)::text;

-- name: RekeyLink :exec
UPDATE activity_links SET item_id = sqlc.arg(new_item_id)::text, alternate_hash = sqlc.arg(alternate_hash)::text,
  pending = false, awaiting_observation = false
WHERE client_id = sqlc.arg(client_id)::integer AND item_id = sqlc.arg(old_item_id)::text;

-- name: MarkPending :exec
UPDATE activity_links SET pending = true WHERE client_id = sqlc.arg(client_id)::integer AND item_id = sqlc.arg(item_id)::text;

-- name: InsertBlocklistEntry :exec
INSERT INTO release_blocklist (movie_id, series_id, source_title, info_hash, indexer_id, quality, message, blocked_at, alternate_hash, title_fingerprint)
VALUES (nullif(sqlc.arg(movie_id)::integer, 0), nullif(sqlc.arg(series_id)::integer, 0), sqlc.arg(source_title)::text,
  sqlc.arg(info_hash)::text, (SELECT id FROM indexers WHERE id = sqlc.arg(indexer_id)::integer), sqlc.arg(quality)::quality,
  sqlc.arg(message)::text, now(), nullif(sqlc.arg(alternate_hash)::text, ''), nullif(sqlc.arg(title_fingerprint)::text, ''));

-- name: DeleteLink :exec
DELETE FROM activity_links WHERE client_id = sqlc.arg(client_id)::integer AND item_id = sqlc.arg(item_id)::text;

-- name: ValidateMedia :one
SELECT CASE WHEN sqlc.arg(movie_id)::integer <> 0 THEN EXISTS (SELECT FROM movies WHERE id = sqlc.arg(movie_id)::integer)
            ELSE (SELECT count(*) FROM episodes WHERE series_id = sqlc.arg(series_id)::integer AND id = ANY(sqlc.arg(episode_ids)::integer[])) = cardinality(sqlc.arg(episode_ids)::integer[])
       END::boolean AS valid;

-- name: InsertLink :execrows
INSERT INTO activity_links (client_id, item_id, movie_id, series_id, episode_ids, origin, source_title, info_hash, quality, indexer_id, alternate_hash, awaiting_observation, title_fingerprint)
VALUES (sqlc.arg(client_id)::integer, sqlc.arg(item_id)::text, nullif(sqlc.arg(movie_id)::integer, 0),
  nullif(sqlc.arg(series_id)::integer, 0), sqlc.arg(episode_ids)::integer[], sqlc.arg(origin)::text, sqlc.arg(source_title)::text,
  sqlc.arg(info_hash)::text, sqlc.arg(quality)::quality, (SELECT id FROM indexers WHERE id = sqlc.arg(indexer_id)::integer),
  nullif(sqlc.arg(alternate_hash)::text, ''), sqlc.arg(awaiting_observation)::boolean, nullif(sqlc.arg(title_fingerprint)::text, ''))
ON CONFLICT (client_id, item_id) DO NOTHING;

-- name: AddHistory :exec
INSERT INTO history (occurred_at, event, movie_id, series_id, episode_id, source_title, download_id, data)
SELECT now(), sqlc.arg(event)::history_event, nullif(sqlc.arg(movie_id)::integer, 0), nullif(sqlc.arg(series_id)::integer, 0),
  episode, sqlc.arg(source_title)::text, sqlc.arg(download_id)::text, sqlc.arg(data)::text
FROM unnest(CASE WHEN sqlc.arg(movie_id)::integer > 0 THEN ARRAY[NULL::integer] ELSE sqlc.arg(episode_ids)::integer[] END) episode;

-- name: ListLinks :many
SELECT l.client_id, l.item_id, coalesce(l.movie_id, 0)::integer AS movie_id, coalesce(l.series_id, 0)::integer AS series_id,
       coverage.episodes::integer[] AS episodes, l.origin, l.pending, l.source_title, l.info_hash,
       coalesce(l.alternate_hash, '')::text AS alternate_hash, l.quality, coalesce(l.indexer_id, 0)::integer AS indexer_id,
       coalesce(l.title_fingerprint, '')::text AS title_fingerprint, l.awaiting_observation,
       (l.awaiting_observation AND l.linked_at > now() - interval '2 minutes')::boolean AS in_observation_grace,
       l.linked_at, effective.episodes::integer[] AS effective_episodes, l.episode_ids, ARRAY(
  SELECT episode.id FROM unnest(CASE WHEN l.movie_id IS NOT NULL THEN ARRAY[0] ELSE effective.episodes END) episode(id)
  WHERE NOT EXISTS (
    SELECT FROM history h WHERE h.download_id IN (l.item_id, l.alternate_hash) AND h.event = 'imported'
      AND h.occurred_at >= l.linked_at AND h.data::jsonb->>'client_id' = l.client_id::text
      AND ((h.movie_id = l.movie_id AND h.episode_id IS NULL) OR (h.series_id = l.series_id AND h.episode_id = episode.id))
  ) ORDER BY episode.id
)::integer[] AS remaining
FROM activity_links l
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id AND id = ANY(l.episode_ids) ORDER BY id
)::integer[] AS episodes) coverage
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id
    AND id = ANY(COALESCE(l.inspected_episode_ids, l.episode_ids)) ORDER BY id
)::integer[] AS episodes) effective
WHERE (sqlc.narg(client_id)::integer IS NULL OR l.client_id = sqlc.narg(client_id)::integer)
  AND (sqlc.narg(item_ids)::text[] IS NULL OR l.item_id = ANY(sqlc.narg(item_ids)::text[]))
ORDER BY l.client_id, l.item_id;

-- name: SettledImportLink :many
SELECT l.client_id, l.item_id, coalesce(l.movie_id, 0)::integer AS movie_id, coalesce(l.series_id, 0)::integer AS series_id,
       coverage.episodes::integer[] AS episodes, l.origin, l.pending, l.source_title, l.info_hash,
       coalesce(l.alternate_hash, '')::text AS alternate_hash, l.quality, coalesce(l.indexer_id, 0)::integer AS indexer_id,
       coalesce(l.title_fingerprint, '')::text AS title_fingerprint, l.awaiting_observation,
       (l.awaiting_observation AND l.linked_at > now() - interval '2 minutes')::boolean AS in_observation_grace,
       l.linked_at, effective.episodes::integer[] AS effective_episodes, l.episode_ids, ARRAY(
  SELECT episode.id FROM unnest(CASE WHEN l.movie_id IS NOT NULL THEN ARRAY[0] ELSE effective.episodes END) episode(id)
  WHERE NOT EXISTS (
    SELECT FROM history h WHERE h.download_id IN (l.item_id, l.alternate_hash) AND h.event = 'imported'
      AND h.occurred_at >= l.linked_at AND h.data::jsonb->>'client_id' = l.client_id::text
      AND ((h.movie_id = l.movie_id AND h.episode_id IS NULL) OR (h.series_id = l.series_id AND h.episode_id = episode.id))
  ) ORDER BY episode.id
)::integer[] AS remaining
FROM activity_links l
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id AND id = ANY(l.episode_ids) ORDER BY id
)::integer[] AS episodes) coverage
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id
    AND id = ANY(COALESCE(l.inspected_episode_ids, l.episode_ids)) ORDER BY id
)::integer[] AS episodes) effective
WHERE l.client_id = sqlc.arg(client_id)::integer AND l.item_id = sqlc.arg(item_id)::text
  AND l.linked_at = sqlc.arg(linked_at)::timestamptz AND NOT l.pending AND NOT l.awaiting_observation
  AND NOT EXISTS (SELECT FROM issues WHERE source = sqlc.arg(source)::issue_source AND scope = sqlc.arg(scope)::text);
