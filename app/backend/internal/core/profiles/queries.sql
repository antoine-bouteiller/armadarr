-- name: HasCurrentGuide :one
SELECT count(*) = 2 AND count(DISTINCT guide_commit) = 1
FROM trash_guide_indexes
WHERE format = $1;

-- name: ReadGuideIndex :many
SELECT media_kind, guide_commit, entries
FROM trash_guide_indexes
WHERE format = $1;

-- name: UpsertGuideIndex :exec
INSERT INTO trash_guide_indexes (media_kind, guide_commit, format, entries, downloaded_at)
SELECT sqlc.arg(media_kind)::media_kind, sqlc.arg(guide_commit)::text, sqlc.arg(format)::integer, sqlc.arg(entries)::text, now()
WHERE NOT EXISTS (
    SELECT 1 FROM trash_guide_indexes
    WHERE media_kind = sqlc.arg(media_kind) AND (guide_commit, format, entries) IS NOT DISTINCT FROM (sqlc.arg(guide_commit), sqlc.arg(format), sqlc.arg(entries))
)
ON CONFLICT (media_kind) DO UPDATE SET
    guide_commit = EXCLUDED.guide_commit,
    format = EXCLUDED.format,
    entries = EXCLUDED.entries,
    downloaded_at = EXCLUDED.downloaded_at
WHERE (trash_guide_indexes.guide_commit, trash_guide_indexes.format, trash_guide_indexes.entries)
   IS DISTINCT FROM (EXCLUDED.guide_commit, EXCLUDED.format, EXCLUDED.entries);

-- name: ListProfiles :many
SELECT id, trash_id, name, quality_profile_title_count(media_kind, id)::bigint AS title_count
FROM quality_profiles
WHERE media_kind = $1
ORDER BY name, trash_id;

-- name: ReadProfile :one
SELECT quality_profiles.*, quality_profile_title_count(media_kind, id)::bigint AS title_count
FROM quality_profiles
WHERE id = $1;

-- name: ReadScoredFormats :many
SELECT f.trash_id, f.name, s.score
FROM quality_profile_scores s
JOIN custom_formats f ON f.id = s.custom_format_id
WHERE s.quality_profile_id = $1
ORDER BY f.name, f.trash_id;

-- name: ListUsedProfilesOutsideSelection :many
SELECT id, trash_id, name, title_count
FROM (
    SELECT id, trash_id, name, quality_profile_title_count(media_kind, id)::bigint AS title_count
    FROM quality_profiles
    WHERE media_kind = $1 AND NOT (trash_id = ANY(sqlc.arg(trash_ids)::text[]))
) AS profiles
WHERE title_count > 0
ORDER BY name, trash_id;

-- name: ListStoredProfiles :many
SELECT id, trash_id, name FROM quality_profiles WHERE media_kind = $1 ORDER BY trash_id;

-- name: ListStoredFormats :many
SELECT id, trash_id, name FROM custom_formats WHERE media_kind = $1 ORDER BY trash_id;

-- name: DeleteProfile :exec
DELETE FROM quality_profiles WHERE id = $1;

-- name: DeleteFormatsOutsideSelection :exec
DELETE FROM custom_formats WHERE media_kind = $1 AND NOT (trash_id = ANY(sqlc.arg(trash_ids)::text[]));

-- name: DeleteSizesOutsideSelection :exec
DELETE FROM quality_definitions WHERE media_kind = $1 AND NOT (quality::text = ANY(sqlc.arg(qualities)::text[]));

-- name: DeleteScoresOutsideSelection :exec
DELETE FROM quality_profile_scores
WHERE quality_profile_id = $1 AND NOT (custom_format_id = ANY(sqlc.arg(format_ids)::uuid[]));

-- name: MoveProfileName :exec
UPDATE quality_profiles SET name = trash_id WHERE id = $1 AND name <> trash_id;

-- name: MoveFormatName :exec
UPDATE custom_formats SET name = trash_id WHERE id = $1 AND name <> trash_id;

-- name: UpsertProfile :exec
INSERT INTO quality_profiles (
    id, media_kind, trash_id, name, upgrade_allowed, items, cutoff,
    min_format_score, cutoff_format_score, min_upgrade_format_score
)
SELECT sqlc.arg(id)::uuid, sqlc.arg(media_kind)::media_kind, sqlc.arg(trash_id)::text, sqlc.arg(name)::text, sqlc.arg(upgrade_allowed)::boolean, sqlc.arg(items)::text, sqlc.arg(cutoff)::text,
       sqlc.arg(min_format_score)::integer, sqlc.arg(cutoff_format_score)::integer, sqlc.arg(min_upgrade_format_score)::integer
WHERE NOT EXISTS (
    SELECT 1 FROM quality_profiles
    WHERE media_kind = sqlc.arg(media_kind) AND trash_id = sqlc.arg(trash_id)
      AND (name, upgrade_allowed, items, cutoff, min_format_score, cutoff_format_score, min_upgrade_format_score)
          IS NOT DISTINCT FROM (sqlc.arg(name), sqlc.arg(upgrade_allowed), sqlc.arg(items), sqlc.arg(cutoff), sqlc.arg(min_format_score), sqlc.arg(cutoff_format_score), sqlc.arg(min_upgrade_format_score))
)
ON CONFLICT (media_kind, trash_id) DO UPDATE SET
    name = EXCLUDED.name,
    upgrade_allowed = EXCLUDED.upgrade_allowed,
    items = EXCLUDED.items,
    cutoff = EXCLUDED.cutoff,
    min_format_score = EXCLUDED.min_format_score,
    cutoff_format_score = EXCLUDED.cutoff_format_score,
    min_upgrade_format_score = EXCLUDED.min_upgrade_format_score
WHERE (
    quality_profiles.name, quality_profiles.upgrade_allowed, quality_profiles.items, quality_profiles.cutoff,
    quality_profiles.min_format_score, quality_profiles.cutoff_format_score, quality_profiles.min_upgrade_format_score
) IS DISTINCT FROM (
    EXCLUDED.name, EXCLUDED.upgrade_allowed, EXCLUDED.items, EXCLUDED.cutoff,
    EXCLUDED.min_format_score, EXCLUDED.cutoff_format_score, EXCLUDED.min_upgrade_format_score
);

-- name: UpsertFormat :exec
INSERT INTO custom_formats (id, media_kind, trash_id, name, include_in_rename, specifications)
SELECT sqlc.arg(id)::uuid, sqlc.arg(media_kind)::media_kind, sqlc.arg(trash_id)::text, sqlc.arg(name)::text, sqlc.arg(include_in_rename)::boolean, sqlc.arg(specifications)::text
WHERE NOT EXISTS (
    SELECT 1 FROM custom_formats
    WHERE media_kind = sqlc.arg(media_kind) AND trash_id = sqlc.arg(trash_id)
      AND (name, include_in_rename, specifications) IS NOT DISTINCT FROM (sqlc.arg(name), sqlc.arg(include_in_rename), sqlc.arg(specifications))
)
ON CONFLICT (media_kind, trash_id) DO UPDATE SET
    name = EXCLUDED.name,
    include_in_rename = EXCLUDED.include_in_rename,
    specifications = EXCLUDED.specifications
WHERE (custom_formats.name, custom_formats.include_in_rename, custom_formats.specifications)
   IS DISTINCT FROM (EXCLUDED.name, EXCLUDED.include_in_rename, EXCLUDED.specifications);

-- name: UpsertScore :exec
INSERT INTO quality_profile_scores (quality_profile_id, custom_format_id, score)
SELECT sqlc.arg(quality_profile_id)::uuid, sqlc.arg(custom_format_id)::uuid, sqlc.arg(score)::integer
WHERE NOT EXISTS (
    SELECT 1 FROM quality_profile_scores WHERE quality_profile_id = sqlc.arg(quality_profile_id) AND custom_format_id = sqlc.arg(custom_format_id) AND score = sqlc.arg(score)
)
ON CONFLICT (quality_profile_id, custom_format_id) DO UPDATE SET score = EXCLUDED.score
WHERE quality_profile_scores.score IS DISTINCT FROM EXCLUDED.score;

-- name: UpsertSize :exec
INSERT INTO quality_definitions (media_kind, quality, min_size, preferred_size, max_size)
SELECT sqlc.arg(media_kind)::media_kind, sqlc.arg(quality)::quality, sqlc.arg(min_size)::double precision, sqlc.narg(preferred_size)::double precision, sqlc.narg(max_size)::double precision
WHERE NOT EXISTS (
    SELECT 1 FROM quality_definitions
    WHERE media_kind = sqlc.arg(media_kind) AND quality = sqlc.arg(quality)
      AND (min_size, preferred_size, max_size) IS NOT DISTINCT FROM (sqlc.arg(min_size), sqlc.narg(preferred_size), sqlc.narg(max_size))
)
ON CONFLICT (media_kind, quality) DO UPDATE SET
    min_size = EXCLUDED.min_size,
    preferred_size = EXCLUDED.preferred_size,
    max_size = EXCLUDED.max_size
WHERE (quality_definitions.min_size, quality_definitions.preferred_size, quality_definitions.max_size)
   IS DISTINCT FROM (EXCLUDED.min_size, EXCLUDED.preferred_size, EXCLUDED.max_size);
