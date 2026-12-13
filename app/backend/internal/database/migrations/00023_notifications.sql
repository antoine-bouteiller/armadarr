-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'notifications.telegram';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'telegram_refused';

ALTER TABLE history ADD COLUMN notified_at timestamptz;
UPDATE history SET notified_at = occurred_at;  -- no backlog on upgrade
CREATE INDEX ON history (id) WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');
