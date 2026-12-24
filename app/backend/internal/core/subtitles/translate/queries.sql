-- name: RecordCall :exec
INSERT INTO translation_provider_calls (provider, occurred_at, kind, failure, elapsed_ms)
VALUES (sqlc.arg(provider), sqlc.arg(occurred_at), sqlc.arg(kind),
  NULLIF(sqlc.arg(failure)::text, '')::subtitle_provider_call_failure, sqlc.arg(elapsed_ms));

-- name: ProviderStats :many
SELECT provider,
  count(*) FILTER (WHERE kind = 'translation') AS translations,
  count(failure) AS failures,
  coalesce(avg(elapsed_ms) FILTER (WHERE failure IS NULL), 0)::double precision AS mean_ms
FROM translation_provider_calls
WHERE occurred_at BETWEEN greatest(sqlc.arg(since)::timestamptz, sqlc.arg(cutoff)::timestamptz) AND sqlc.arg(as_of)::timestamptz
GROUP BY provider;

-- name: PruneCalls :exec
DELETE FROM translation_provider_calls WHERE occurred_at < sqlc.arg(cutoff)::timestamptz;
