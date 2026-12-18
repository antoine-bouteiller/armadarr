-- name: IssueTitles :many
-- A title is the movie or series whose folder is the subject or holds it. Episodes are those of
-- the media file whose path is the subject.
SELECT i.id, t.title, COALESCE(t.year, 0)::integer AS year,
       COALESCE(e.seasons, '{}')::integer[] AS seasons, COALESCE(e.numbers, '{}')::integer[] AS numbers
FROM issues i
JOIN LATERAL (
  SELECT m.title, m.year FROM movies m WHERE i.subject = m.path OR starts_with(i.subject, m.path || '/')
  UNION ALL
  SELECT s.title, s.year FROM series s WHERE i.subject = s.path OR starts_with(i.subject, s.path || '/')
  LIMIT 1
) t ON true
LEFT JOIN LATERAL (
  SELECT array_agg(ep.season_number) AS seasons, array_agg(ep.episode_number) AS numbers
  FROM media_files f JOIN episodes ep ON ep.media_file_id = f.id
  WHERE f.path = i.subject
) e ON true
WHERE i.id = ANY(sqlc.arg(ids)::integer[]);
