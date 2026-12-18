-- +goose Up
-- A video can miss several full subtitles, so each issue's subject becomes the sidecar path it awaits.
UPDATE issues SET subject = regexp_replace(subject, '\.[^./]*$', '') || '.' || (params->>'language') || '.srt'
WHERE source = 'subtitles.search' AND reason = 'missing_subtitle';

-- +goose Down
-- The next subtitles.search run recreates them under the video path.
DELETE FROM issues WHERE source = 'subtitles.search' AND reason = 'missing_subtitle';
