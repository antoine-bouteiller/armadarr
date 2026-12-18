-- name: ListClients :many
SELECT * FROM download_clients ORDER BY name;

-- name: GetClient :one
SELECT * FROM download_clients WHERE id = $1;

-- name: GetDefaultClient :one
SELECT * FROM download_clients WHERE is_default;

-- name: LockClients :exec
LOCK TABLE download_clients IN SHARE ROW EXCLUSIVE MODE;

-- name: EnsureDefaultClient :exec
UPDATE download_clients SET is_default = true
WHERE NOT EXISTS (SELECT 1 FROM download_clients WHERE is_default)
  AND id = (SELECT id FROM download_clients WHERE enabled ORDER BY id LIMIT 1);

-- name: ClearDefaultClient :exec
UPDATE download_clients SET is_default = false WHERE is_default;

-- name: SetDefaultClient :exec
UPDATE download_clients SET is_default = true WHERE id = $1;

-- name: CreateClient :one
INSERT INTO download_clients (name, kind, enabled, settings)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- name: SetClientSecrets :exec
UPDATE download_clients SET secrets = $2 WHERE id = $1;

-- name: UpdateClient :exec
UPDATE download_clients
SET name = $2, enabled = $3, settings = $4, is_default = is_default AND $3,
    secrets = CASE WHEN sqlc.arg(replace_secrets)::boolean THEN sqlc.narg(new_secrets) ELSE secrets END
WHERE id = $1;

-- name: DeleteClient :execrows
DELETE FROM download_clients WHERE id = $1;

-- name: LockClientsForDispatch :exec
-- SHARE conflicts with the lock taken by mutate, but permits other readers.
LOCK TABLE download_clients IN SHARE MODE;
