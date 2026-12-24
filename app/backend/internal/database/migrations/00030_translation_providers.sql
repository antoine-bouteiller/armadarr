-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'subtitles.translation';

CREATE TYPE translation_provider_kind AS ENUM ('gemini', 'google_translate');
CREATE TYPE translation_provider_call_kind AS ENUM ('translation', 'test');

-- The provider configuration stays in the sealed subtitles.translation setting.
CREATE TABLE translation_provider_calls (
  id          integer     GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  provider    translation_provider_kind NOT NULL,
  occurred_at timestamptz NOT NULL,
  kind        translation_provider_call_kind NOT NULL,
  failure     subtitle_provider_call_failure,
  elapsed_ms  integer     NOT NULL CHECK (elapsed_ms >= 0)
);
CREATE INDEX ON translation_provider_calls (occurred_at);

-- +goose Down
DROP TABLE translation_provider_calls;
DROP TYPE translation_provider_call_kind;
DROP TYPE translation_provider_kind;
