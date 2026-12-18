-- name: OpenIssue :one
SELECT id, source, scope, subject, reason, params, first_seen_at, dismissed_at, notified_at
FROM issues WHERE id = $1 AND first_seen_at = $2 AND dismissed_at IS NULL;

-- name: PendingHistory :many
-- An imported row takes its grab's details from the grabbed row of the same client and download,
-- and its size from the file it imported.
SELECT h.id, h.event, h.download_id, h.data,
       COALESCE(m.title, s.title, '') AS title, COALESCE(m.year, s.year, 0) AS year,
       e.season_number, e.episode_number,
       COALESCE(g.data, '{}') AS grab_data, f.id AS file_id, f.size_bytes AS file_size
FROM history h
LEFT JOIN movies m ON m.id = h.movie_id
LEFT JOIN series s ON s.id = h.series_id
LEFT JOIN episodes e ON e.id = h.episode_id
LEFT JOIN media_files f ON h.event = 'imported' AND (f.id = e.media_file_id OR f.movie_id = h.movie_id)
LEFT JOIN LATERAL (
  SELECT g.data FROM history g
  WHERE h.event = 'imported' AND g.event = 'grabbed' AND g.download_id = h.download_id
    AND g.data::jsonb->'client_id' = h.data::jsonb->'client_id'
  ORDER BY g.id DESC LIMIT 1
) g ON true
WHERE h.notified_at IS NULL AND h.event IN ('grabbed', 'imported')
ORDER BY h.id;

-- name: MarkHistoryNotified :exec
UPDATE history SET notified_at = now()
WHERE id = ANY(sqlc.arg(ids)::integer[]) AND notified_at IS NULL;

-- name: SkipPendingHistory :exec
UPDATE history SET notified_at = now()
WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');
