-- +goose Up
CREATE TYPE task_name AS ENUM ();  -- each job's owner migration adds its name
CREATE TYPE issue_source AS ENUM ();  -- each owner's migration adds its sources
CREATE TYPE issue_reason AS ENUM ('unexpected_error');

CREATE TABLE task_runs (
  name        task_name   PRIMARY KEY,
  started_at  timestamptz NOT NULL,
  finished_at timestamptz NOT NULL,
  failures    integer     NOT NULL CHECK (failures >= 0)  -- consecutive failed runs
);

CREATE TABLE issues (
  id            integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source        issue_source NOT NULL,
  scope         text         NOT NULL,
  subject       text         NOT NULL,
  reason        issue_reason NOT NULL,
  message       text         NOT NULL,
  first_seen_at timestamptz  NOT NULL,
  dismissed_at  timestamptz,
  notified_at   timestamptz,
  UNIQUE (source, scope, subject)
);
CREATE INDEX ON issues (first_seen_at);

-- +goose Down
DROP TABLE issues;
DROP TABLE task_runs;
DROP TYPE issue_reason;
DROP TYPE issue_source;
DROP TYPE task_name;
