-- +goose Up
CREATE TABLE download_clients (
  id       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text    NOT NULL UNIQUE,
  kind     text    NOT NULL,
  enabled  boolean NOT NULL,
  settings text    NOT NULL,
  secrets  text    CHECK (secrets ~ '^v[0-9]+:')
);

-- +goose Down
DROP TABLE download_clients;
