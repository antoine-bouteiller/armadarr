-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'downloads.poller';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'client_unreachable';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'client_misconfigured';

-- +goose Down
-- The enum values remain so a rollback does not recreate shared types.
DELETE FROM issues WHERE source = 'downloads.poller';
