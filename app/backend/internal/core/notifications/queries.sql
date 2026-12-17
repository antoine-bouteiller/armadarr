-- name: OpenIssue :one
SELECT id, source, scope, subject, reason, params, first_seen_at, dismissed_at, notified_at
FROM issues WHERE id = $1 AND first_seen_at = $2 AND dismissed_at IS NULL;

-- name: PendingHistory :many
SELECT h.id, h.event, h.download_id, h.source_title, h.data,
       COALESCE(m.title, s.title, '') AS title, COALESCE(m.year, s.year, 0) AS year,
       e.season_number, e.episode_number
FROM history h
LEFT JOIN movies m ON m.id = h.movie_id
LEFT JOIN series s ON s.id = h.series_id
LEFT JOIN episodes e ON e.id = h.episode_id
WHERE h.notified_at IS NULL AND h.event IN ('grabbed', 'imported')
ORDER BY h.id;

-- name: MarkHistoryNotified :exec
UPDATE history SET notified_at = now()
WHERE id = ANY(sqlc.arg(ids)::integer[]) AND notified_at IS NULL;

-- name: SkipPendingHistory :exec
UPDATE history SET notified_at = now()
WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');
