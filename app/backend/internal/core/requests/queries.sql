-- name: PendingTitles :many
SELECT DISTINCT tmdb_id FROM media_requests
WHERE media_kind = sqlc.arg(kind) AND tmdb_id = ANY(sqlc.arg(tmdb_ids)::integer[]) AND status = 'pending';

-- name: PendingSeasons :many
SELECT DISTINCT s.season_number FROM media_request_seasons s JOIN media_requests r ON r.id = s.media_request_id
WHERE r.media_kind = sqlc.arg(kind) AND r.tmdb_id = sqlc.arg(tmdb_id) AND r.status = 'pending';

-- name: InsertRequest :one
INSERT INTO media_requests (user_id, requested_by, media_kind, tmdb_id, status, requested_at, decided_at, decided_by)
SELECT sqlc.narg(user_id)::integer, sqlc.narg(requested_by)::text, sqlc.arg(kind)::media_kind,
       sqlc.arg(tmdb_id)::integer, sqlc.arg(status)::request_status, written_at,
       CASE WHEN sqlc.arg(status)::request_status <> 'pending' THEN written_at END, sqlc.narg(decided_by)::text
FROM (SELECT clock_timestamp() AS written_at) stamp
RETURNING *;

-- name: InsertRequestSeasons :exec
INSERT INTO media_request_seasons (media_request_id, season_number)
SELECT sqlc.arg(request_id), unnest(sqlc.arg(seasons)::integer[]);

-- name: ListRequests :many
SELECT sqlc.embed(r), COALESCE(u.email, r.requested_by, '')::text AS requester,
       ARRAY(SELECT s.season_number FROM media_request_seasons s WHERE s.media_request_id = r.id ORDER BY s.season_number)::integer[] AS seasons
FROM media_requests r LEFT JOIN users u ON u.id = r.user_id
WHERE sqlc.arg(all_requesters)::boolean OR u.email = sqlc.narg(email) OR r.requested_by = sqlc.narg(login)
ORDER BY r.requested_at DESC, r.id DESC;

-- name: GetRequest :one
SELECT sqlc.embed(r), COALESCE(u.email, '')::text AS email,
       ARRAY(SELECT s.season_number FROM media_request_seasons s WHERE s.media_request_id = r.id ORDER BY s.season_number)::integer[] AS seasons
FROM media_requests r LEFT JOIN users u ON u.id = r.user_id
WHERE r.id = $1;

-- name: DecideRequest :execrows
UPDATE media_requests SET status = sqlc.arg(status), decided_at = clock_timestamp(), decided_by = sqlc.arg(login)
WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: DeleteRequest :execrows
DELETE FROM media_requests WHERE id = $1 AND status = 'pending';
