-- name: ClearItems :exec
DELETE FROM plex_items;

-- name: ClearParts :exec
DELETE FROM plex_parts;

-- name: ListItems :many
SELECT COALESCE(movie_id,0)::integer AS movie_id, COALESCE(series_id,0)::integer AS series_id,
  path, scanned_at, checked_at, COALESCE(rating_key,'')::text AS rating_key,
  COALESCE(language_override::text,'')::text AS language_override, refresh_pending
FROM plex_items;

-- name: SaveItem :exec
WITH incoming AS (SELECT NULLIF(sqlc.arg(movie_id)::integer, 0) AS movie_id,
              NULLIF(sqlc.arg(series_id)::integer, 0) AS series_id,
              sqlc.arg(path)::text AS path, sqlc.arg(scanned_at)::timestamptz AS scanned_at,
              sqlc.narg(checked_at)::timestamptz AS checked_at, NULLIF(sqlc.arg(rating_key)::text, '') AS rating_key,
              NULLIF(sqlc.arg(language_override)::text, '')::language AS language_override,
              sqlc.arg(refresh_pending)::boolean AS refresh_pending), updated AS (
  UPDATE plex_items p SET path=r.path, scanned_at=r.scanned_at, checked_at=r.checked_at,
    rating_key=r.rating_key, language_override=r.language_override, refresh_pending=r.refresh_pending
  FROM incoming r WHERE p.movie_id=r.movie_id OR p.series_id=r.series_id RETURNING 1
)
INSERT INTO plex_items (movie_id, series_id, path, scanned_at, checked_at, rating_key, language_override, refresh_pending)
SELECT * FROM incoming WHERE NOT EXISTS (SELECT FROM updated);

-- name: DeleteParts :exec
DELETE FROM plex_parts WHERE media_file_id = ANY(sqlc.arg(ids)::integer[]);

-- name: ListParts :many
SELECT media_file_id, path, size_bytes, modified_at, COALESCE(part_id,'')::text AS part_id,
  COALESCE(audio_language::text,'')::text AS audio_language,
  COALESCE(native_language::text,'')::text AS native_language, checked_at
FROM plex_parts;

-- name: SavePart :exec
INSERT INTO plex_parts (media_file_id,path,size_bytes,modified_at,part_id,audio_language,native_language,checked_at)
VALUES ($1,$2,$3,$4,NULLIF(sqlc.arg(part_id)::text,''),NULLIF(sqlc.arg(audio_language)::text,'')::language,
  NULLIF(sqlc.arg(native_language)::text,'')::language,sqlc.arg(checked_at)::timestamptz)
ON CONFLICT (media_file_id) DO UPDATE SET path=EXCLUDED.path, size_bytes=EXCLUDED.size_bytes,
  modified_at=EXCLUDED.modified_at, part_id=EXCLUDED.part_id, audio_language=EXCLUDED.audio_language,
  native_language=EXCLUDED.native_language, checked_at=EXCLUDED.checked_at;

-- name: RatingKey :one
SELECT COALESCE(MAX(rating_key),'')::text FROM plex_items
WHERE movie_id = NULLIF(sqlc.arg(movie_id)::integer, 0) OR series_id = NULLIF(sqlc.arg(series_id)::integer, 0);
