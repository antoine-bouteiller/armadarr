-- +goose Up
ALTER TABLE download_clients
  ADD COLUMN is_default boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT download_clients_default_enabled CHECK (NOT is_default OR enabled);

UPDATE download_clients SET is_default = true
WHERE id = (SELECT id FROM download_clients WHERE enabled ORDER BY id LIMIT 1);

CREATE UNIQUE INDEX download_clients_one_default ON download_clients (is_default) WHERE is_default;

-- +goose Down
DROP INDEX download_clients_one_default;
ALTER TABLE download_clients DROP COLUMN is_default;
