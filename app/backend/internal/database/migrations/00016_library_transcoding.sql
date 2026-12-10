-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'transcoding.library';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'transcoding.library';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'transcode_failed';

-- +goose Down
DELETE FROM issues WHERE source='transcoding.library';
DELETE FROM task_runs WHERE name='transcoding.library';
