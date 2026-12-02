-- name: ListClients :many
SELECT id, name, kind, enabled, settings, (secrets IS NOT NULL)::boolean AS has_password
FROM download_clients ORDER BY name;

-- name: GetClient :one
SELECT id, name, kind, enabled, settings, (secrets IS NOT NULL)::boolean AS has_password
FROM download_clients WHERE id = $1;

-- name: GetClientSecrets :one
SELECT secrets FROM download_clients WHERE id = $1;

-- name: LockClientKind :one
SELECT kind FROM download_clients WHERE id = $1 FOR UPDATE;

-- name: CreateClient :one
INSERT INTO download_clients (id, name, kind, enabled, settings, secrets)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, name, kind, enabled, settings, (secrets IS NOT NULL)::boolean AS has_password;

-- name: UpdateClient :one
UPDATE download_clients
SET name = $2, enabled = $3, settings = $4,
    secrets = CASE WHEN sqlc.arg(replace_secrets)::boolean THEN sqlc.narg(new_secrets) ELSE secrets END
WHERE id = $1
RETURNING id, name, kind, enabled, settings, (secrets IS NOT NULL)::boolean AS has_password;

-- name: DeleteClient :execrows
DELETE FROM download_clients WHERE id = $1;
