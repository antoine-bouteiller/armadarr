-- name: FindUser :one
SELECT id, auto_approve, locale FROM users WHERE email = $1;

-- name: SetLocale :exec
UPDATE users SET locale = $2 WHERE id = $1;

-- name: InsertUser :one
INSERT INTO users (email, username, auto_approve, created_at)
VALUES (sqlc.arg(email), sqlc.arg(email), sqlc.arg(auto_approve), now())
ON CONFLICT (email) DO NOTHING
RETURNING id, auto_approve;

-- name: ListUsers :many
SELECT u.id, u.email, u.created_at, u.auto_approve, count(r.id)::integer AS request_count
FROM users u LEFT JOIN media_requests r ON u.id = r.user_id
GROUP BY u.id ORDER BY u.email;

-- name: SetAutoApprove :execrows
UPDATE users SET auto_approve = $2 WHERE id = $1;
