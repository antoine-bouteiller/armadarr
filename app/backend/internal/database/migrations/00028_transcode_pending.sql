-- +goose Up
-- Subtitle wants wait for transcoding to decide each file. The next discovery settles existing rows.
ALTER TABLE media_files ADD COLUMN transcode_pending boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE media_files DROP COLUMN transcode_pending;
