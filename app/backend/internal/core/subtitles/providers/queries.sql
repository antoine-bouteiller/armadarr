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

-- name: AccountStats :many
SELECT a.id AS provider_id, w.days::integer AS days, count(c.id) AS calls,
  count(c.id) FILTER (WHERE c.kind = 'automatic_search') AS automatic_searches,
  count(c.id) FILTER (WHERE c.kind = 'interactive_search') AS interactive_searches,
  count(c.id) FILTER (WHERE c.kind = 'download') AS downloads,
  count(c.id) FILTER (WHERE c.kind = 'auth') AS auth,
  count(c.id) FILTER (WHERE c.kind = 'test') AS tests,
  count(c.failure) AS failures
FROM subtitle_providers a CROSS JOIN (VALUES (1), (7), (30), (90)) AS w(days)
LEFT JOIN subtitle_provider_calls c ON c.subtitle_provider_id = a.id
  AND c.occurred_at BETWEEN sqlc.arg(as_of)::timestamptz - w.days * interval '24 hours' AND sqlc.arg(as_of)
GROUP BY a.id, w.days ORDER BY a.id, w.days;

-- name: PruneCalls :exec
DELETE FROM subtitle_provider_calls WHERE occurred_at < sqlc.arg(cutoff)::timestamptz;

-- name: ListAccounts :many
SELECT id, kind::text AS kind, name, enabled, priority, settings, (secrets IS NOT NULL)::boolean AS has_credentials
FROM subtitle_providers ORDER BY priority, id;

-- name: GetAccount :one
SELECT id, name, kind, enabled, priority, settings, secrets FROM subtitle_providers WHERE id=$1;

-- name: InsertAccount :one
INSERT INTO subtitle_providers (kind, name, enabled, priority, settings)
VALUES (sqlc.arg(kind), sqlc.arg(name), sqlc.arg(enabled), sqlc.arg(priority), sqlc.arg(settings)) RETURNING id;

-- name: SetAccountSecrets :exec
UPDATE subtitle_providers SET secrets=sqlc.arg(secrets)::text WHERE id=sqlc.arg(id);

-- name: LockAccount :one
SELECT id, name, kind, enabled, priority, settings, secrets FROM subtitle_providers WHERE id=$1 FOR UPDATE;

-- name: UpdateAccount :exec
UPDATE subtitle_providers SET name=sqlc.arg(name), enabled=sqlc.arg(enabled), priority=sqlc.arg(priority), settings=sqlc.arg(settings), secrets=sqlc.narg(secrets)
WHERE id=sqlc.arg(id);

-- name: DeleteAccount :execrows
DELETE FROM subtitle_providers WHERE id=$1;
