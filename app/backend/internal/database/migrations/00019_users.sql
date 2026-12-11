-- +goose Up
CREATE TYPE interface_locale AS ENUM ('en', 'fr');

CREATE TABLE users (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email        text        NOT NULL UNIQUE CHECK (email = lower(email)),
  username     text        NOT NULL,
  auto_approve boolean     NOT NULL,
  locale       interface_locale,  -- NULL follows the browser
  created_at   timestamptz NOT NULL
);

-- +goose Down
DROP TABLE users;
DROP TYPE interface_locale;
