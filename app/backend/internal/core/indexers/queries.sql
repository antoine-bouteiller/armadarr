-- name: ListIndexers :many
SELECT id, kind, name, enabled, last_resort, rss, settings, (secrets IS NOT NULL)::boolean AS has_secret
FROM indexers ORDER BY id;

-- name: GetIndexer :one
SELECT id, kind, name, enabled, last_resort, rss, settings, (secrets IS NOT NULL)::boolean AS has_secret
FROM indexers WHERE id = $1;

-- name: LockIndexer :one
SELECT id, kind, name, enabled, last_resort, rss, settings, (secrets IS NOT NULL)::boolean AS has_secret
FROM indexers WHERE id = $1 FOR UPDATE;

-- name: CreateIndexer :one
INSERT INTO indexers (kind, name, last_resort, rss, settings)
VALUES ('torznab', $1, $2, $3, $4)
RETURNING id;

-- name: SetIndexerSecrets :exec
UPDATE indexers SET secrets = $2 WHERE id = $1;

-- name: UpdateIndexer :exec
UPDATE indexers
SET name = $2, enabled = $3, last_resort = $4, rss = $5, settings = $6,
    secrets = CASE WHEN sqlc.arg(replace_secrets)::boolean THEN sqlc.narg(new_secrets) ELSE secrets END
WHERE id = $1;

-- name: DeleteTorznabIndexer :execrows
DELETE FROM indexers WHERE id = $1 AND kind = 'torznab';

-- name: GetIndexerSecrets :one
SELECT secrets FROM indexers WHERE id = $1;

-- name: GetIndexerSettingsAndSecrets :one
SELECT kind, settings, secrets FROM indexers WHERE id = $1;

-- name: RecordIndexerCall :exec
INSERT INTO indexer_calls (indexer_id, occurred_at, kind, query, failure, elapsed_ms, result_count)
VALUES ($1, now(), $2, $3, $4, $5, $6);

-- name: GetIndexerStats :many
SELECT i.id,
    count(*) FILTER (WHERE c.kind IN ('automatic_search', 'interactive_search')) AS queries,
    count(*) FILTER (WHERE c.kind = 'rss') AS rss_queries,
    count(*) FILTER (WHERE c.kind = 'grab') AS grabs,
    count(c.failure) AS failures,
    coalesce(avg(c.elapsed_ms) FILTER (WHERE c.failure IS NULL), 0)::double precision AS mean_ms
FROM indexers i LEFT JOIN indexer_calls c ON c.indexer_id = i.id
    AND c.occurred_at >= greatest(sqlc.arg(since)::timestamptz, now() - make_interval(days => sqlc.arg(retention_days)::int))
GROUP BY i.id ORDER BY i.id;

-- name: PruneIndexerCalls :exec
DELETE FROM indexer_calls WHERE occurred_at < now() - make_interval(days => sqlc.arg(retention_days)::int);
