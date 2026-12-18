-- name: SubtitleBlocked :one
SELECT EXISTS(SELECT 1 FROM subtitle_blocklist WHERE provider=sqlc.arg(provider) AND provider_subtitle_id=sqlc.arg(provider_subtitle_id));

-- name: RecordProviderCalls :batchexec
INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, failure, elapsed_ms, result_count)
VALUES (sqlc.arg(subtitle_provider_id), sqlc.arg(occurred_at), sqlc.arg(kind), sqlc.arg(query),
  NULLIF(sqlc.arg(failure)::text, '')::subtitle_provider_call_failure, sqlc.arg(elapsed_ms), sqlc.narg(result_count));

-- name: BlockedSubtitles :many
SELECT b.provider::text AS provider, b.provider_subtitle_id FROM subtitle_blocklist b
JOIN ROWS FROM (unnest(sqlc.arg(kinds)::text[]), unnest(sqlc.arg(upstream_ids)::text[])) AS wanted(kind, id)
  ON b.provider=wanted.kind::subtitle_provider_kind AND b.provider_subtitle_id=wanted.id;

-- name: GetProviderStats :many
SELECT a.id AS provider_id,
  count(*) FILTER (WHERE c.kind IN ('automatic_search', 'interactive_search')) AS searches,
  count(*) FILTER (WHERE c.kind = 'download') AS downloads,
  count(c.failure) AS failures,
  coalesce(avg(c.elapsed_ms) FILTER (WHERE c.failure IS NULL), 0)::double precision AS mean_ms
FROM subtitle_providers a LEFT JOIN subtitle_provider_calls c ON c.subtitle_provider_id = a.id
  AND c.occurred_at BETWEEN greatest(sqlc.arg(since)::timestamptz, sqlc.arg(cutoff)::timestamptz) AND sqlc.arg(as_of)::timestamptz
GROUP BY a.id ORDER BY a.id;

-- name: PruneCalls :exec
DELETE FROM subtitle_provider_calls WHERE occurred_at < sqlc.arg(cutoff)::timestamptz;

-- name: ListAccounts :many
SELECT id, kind::text AS kind, name, enabled, settings, (secrets IS NOT NULL)::boolean AS has_credentials
FROM subtitle_providers;

-- name: GetAccount :one
SELECT id, name, kind, enabled, settings, secrets FROM subtitle_providers WHERE id=$1;

-- name: LockAccount :one
SELECT id, name, kind, enabled, settings, secrets FROM subtitle_providers WHERE id=$1 FOR UPDATE;

-- name: UpdateAccount :exec
UPDATE subtitle_providers SET enabled=sqlc.arg(enabled), settings=sqlc.arg(settings), secrets=sqlc.narg(secrets)
WHERE id=sqlc.arg(id);
