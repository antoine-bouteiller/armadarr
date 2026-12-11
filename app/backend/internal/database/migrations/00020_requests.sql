-- +goose Up
ALTER TYPE setting_key ADD VALUE IF NOT EXISTS 'requests.defaults';

CREATE TYPE request_status AS ENUM ('pending', 'approved', 'declined');

CREATE TABLE media_requests (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id      integer        REFERENCES users ON DELETE CASCADE,  -- NULL when requested_by is set
  requested_by text,                                               -- an admin's Tailscale login that is not an email
  media_kind   media_kind     NOT NULL,
  tmdb_id      integer        NOT NULL,
  status       request_status NOT NULL,
  requested_at timestamptz    NOT NULL,
  decided_at   timestamptz,
  decided_by   text,                                               -- the admin's Tailscale login; NULL for an auto-approval
  CHECK ((status = 'pending') = (decided_at IS NULL)),
  CHECK ((user_id IS NULL) <> (requested_by IS NULL))
);
CREATE INDEX ON media_requests (media_kind, tmdb_id);
CREATE INDEX ON media_requests (user_id);

CREATE TABLE media_request_seasons (
  media_request_id integer NOT NULL REFERENCES media_requests ON DELETE CASCADE,
  season_number    integer NOT NULL,
  PRIMARY KEY (media_request_id, season_number)
);
