-- name: ListClients :many
SELECT id, name, kind, enabled, settings, secrets
FROM download_clients ORDER BY name;

-- name: GetClient :one
SELECT id, name, kind, enabled, settings, secrets
FROM download_clients WHERE id = $1;

-- name: LockClientKind :one
SELECT kind FROM download_clients WHERE id = $1 FOR UPDATE;

-- name: CreateClient :one
INSERT INTO download_clients (name, kind, enabled, settings)
VALUES ($1, $2, $3, $4)
RETURNING id, name, kind, enabled, settings, secrets;

-- name: SetClientSecrets :one
UPDATE download_clients SET secrets = $2 WHERE id = $1
RETURNING id, name, kind, enabled, settings, secrets;

-- name: UpdateClient :one
UPDATE download_clients
SET name = $2, enabled = $3, settings = $4,
    secrets = CASE WHEN sqlc.arg(replace_secrets)::boolean THEN sqlc.narg(new_secrets) ELSE secrets END
WHERE id = $1
RETURNING id, name, kind, enabled, settings, secrets;

-- name: DeleteClient :execrows
DELETE FROM download_clients WHERE id = $1;
