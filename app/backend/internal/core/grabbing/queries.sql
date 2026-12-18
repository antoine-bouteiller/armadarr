-- name: CatalogFiles :many
SELECT id, path, size_bytes, modified_at, quality, quality_revision, release_group, edition, scene_name
FROM media_files;

-- name: CatalogMovies :many
-- Use the same UTC release thresholds as the library's movie read, including the
-- 90-day fallback only when neither digital nor physical release is known.
SELECT m.id, m.tmdb_id, m.imdb_id, m.title, m.year, m.overview, m.poster_path, m.runtime_minutes,
       m.tmdb_rating, m.tmdb_votes, COALESCE(m.original_language_override, m.original_language) AS effective_language, m.original_language,
       COALESCE(m.original_language_override::text, '')::text AS original_language_override, m.path, m.quality_profile_id, m.added_at, m.refreshed_at,
       m.minimum_availability, m.in_cinemas_on, m.digital_release_on, m.physical_release_on, f.id AS file_id,
       COALESCE(m.minimum_availability = 'announced'
             OR (m.minimum_availability = 'in_cinemas' AND m.in_cinemas_on <= sqlc.arg(today)::date)
             OR COALESCE(LEAST(m.digital_release_on, m.physical_release_on), m.in_cinemas_on + 90) <= sqlc.arg(today)::date, FALSE)::boolean AS available,
       ARRAY(SELECT a.title FROM movie_alternate_titles a WHERE a.movie_id = m.id ORDER BY a.clean_title)::text[] AS alternate_titles
FROM movies m LEFT JOIN media_files f ON f.movie_id = m.id
ORDER BY m.title, m.id;

-- name: CatalogSeries :many
SELECT s.id, s.tmdb_id, s.imdb_id, s.title, s.year, s.overview, s.poster_path, s.runtime_minutes,
       s.tmdb_rating, s.tmdb_votes, COALESCE(s.original_language_override, s.original_language) AS effective_language, s.original_language,
       COALESCE(s.original_language_override::text, '')::text AS original_language_override, s.path, s.quality_profile_id, s.added_at, s.refreshed_at,
       s.tvdb_id, s.status, s.series_type, s.season_folder,
       ARRAY(SELECT a.title FROM series_alternate_titles a WHERE a.series_id = s.id ORDER BY a.clean_title)::text[] AS alternate_titles
FROM series s
ORDER BY s.title, s.id;

-- name: CatalogSeasons :many
SELECT s.series_id, s.season_number, s.selected, e.id AS episode_id, e.tvdb_id, e.episode_number, e.absolute_number,
       e.title, e.overview, e.aired_at, e.runtime_minutes, e.media_file_id
FROM seasons s LEFT JOIN episodes e USING (series_id, season_number)
ORDER BY s.series_id, s.season_number, e.episode_number;

-- name: EvaluationProfile :one
SELECT media_kind, items, cutoff, upgrade_allowed, min_format_score, cutoff_format_score, min_upgrade_format_score
FROM quality_profiles WHERE id = sqlc.arg(id)::integer;

-- name: EvaluationFormats :many
SELECT f.name, s.score, f.specifications, f.include_in_rename
FROM quality_profile_scores s
JOIN custom_formats f ON f.id = s.custom_format_id
WHERE s.quality_profile_id = sqlc.arg(profile_id)::integer
ORDER BY f.name, f.trash_id;

-- name: EvaluationSizes :many
SELECT quality, min_size, preferred_size, max_size
FROM quality_definitions WHERE media_kind = sqlc.arg(kind)::media_kind;
