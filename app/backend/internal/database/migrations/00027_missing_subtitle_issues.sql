-- +goose Up
-- Only the subtitles job opens a missing subtitle issue now, once it cannot fix the want itself.
-- Held-back issues would otherwise all be sent on the next notifier poll.
DELETE FROM issues WHERE source = 'subtitles.search' AND reason = 'missing_subtitle' AND params->>'alert' IS DISTINCT FROM 'true';
UPDATE issues SET params = params - 'alert' WHERE source = 'subtitles.search' AND reason = 'missing_subtitle';

-- +goose Down
UPDATE issues SET params = params || '{"alert":"true"}' WHERE source = 'subtitles.search' AND reason = 'missing_subtitle';
