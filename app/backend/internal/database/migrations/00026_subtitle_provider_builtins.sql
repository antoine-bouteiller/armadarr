-- +goose Up
WITH ranked AS (
  SELECT id, row_number() OVER (PARTITION BY kind ORDER BY (secrets IS NOT NULL) DESC, priority, id) AS rank
  FROM subtitle_providers
)
DELETE FROM subtitle_providers USING ranked WHERE subtitle_providers.id = ranked.id AND ranked.rank > 1;

DELETE FROM issues
WHERE source = 'subtitles.providers'
  AND NOT EXISTS (SELECT 1 FROM subtitle_providers WHERE issues.scope = 'provider/' || subtitle_providers.id);

UPDATE subtitle_providers AS p
SET name = p.name || CASE WHEN EXISTS (SELECT 1 FROM subtitle_providers WHERE name = p.name || '/') THEN '//' ELSE '/' END
WHERE (kind = 'opensubtitlescom' AND name = 'Subvault') OR (kind = 'gestdown' AND name = 'OpenSubtitles.com');

UPDATE subtitle_providers
SET name = CASE kind WHEN 'opensubtitlescom' THEN 'OpenSubtitles.com' ELSE 'Subvault' END;

UPDATE subtitle_providers SET enabled = false WHERE kind = 'opensubtitlescom' AND secrets IS NULL;

ALTER TABLE subtitle_providers
  DROP COLUMN priority,
  ADD UNIQUE (kind),
  ADD CHECK (kind = 'opensubtitlescom' OR secrets IS NULL),
  ADD CHECK (kind <> 'opensubtitlescom' OR NOT enabled OR secrets IS NOT NULL);

INSERT INTO subtitle_providers (kind, name, enabled, settings) VALUES
  ('opensubtitlescom', 'OpenSubtitles.com', false, '{"use_hash":true}'),
  ('gestdown', 'Subvault', false, '{}')
ON CONFLICT (kind) DO NOTHING;
