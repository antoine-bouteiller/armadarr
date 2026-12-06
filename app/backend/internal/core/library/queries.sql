-- name: InsertRootFolder :one
INSERT INTO root_folders (media_kind, path) VALUES ($1, $2)
RETURNING id;

-- name: ListRootPaths :many
SELECT path FROM root_folders;

-- name: ListRootFolders :many
SELECT r.id, r.media_kind, r.path,
  (CASE r.media_kind
     WHEN 'movie' THEN (SELECT count(*) FROM movies m WHERE regexp_replace(m.path, '/[^/]+$', '') = rtrim(r.path, '/'))
     WHEN 'series' THEN (SELECT count(*) FROM series s WHERE regexp_replace(s.path, '/[^/]+$', '') = rtrim(r.path, '/'))
   END)::bigint AS title_count
FROM root_folders r
ORDER BY r.path;

-- name: ResolveDefaultIDs :one
SELECT
  COALESCE((SELECT id FROM root_folders
    WHERE media_kind = sqlc.arg(kind)::media_kind AND id = sqlc.arg(root_folder_id)::integer), 0)::integer AS root_folder_id,
  COALESCE((SELECT id FROM quality_profiles
    WHERE media_kind = sqlc.arg(kind)::media_kind
    ORDER BY (id = sqlc.arg(quality_profile_id)::integer) DESC, name
    LIMIT 1), 0)::integer AS quality_profile_id;
