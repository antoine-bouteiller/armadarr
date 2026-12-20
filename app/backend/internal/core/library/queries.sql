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
WHERE sqlc.narg(root_id)::integer IS NULL OR r.id = sqlc.narg(root_id)::integer
ORDER BY r.path;

-- name: ResolveDefaultIDs :one
SELECT
  COALESCE((SELECT id FROM root_folders
    WHERE media_kind = sqlc.arg(kind)::media_kind AND id = sqlc.arg(root_folder_id)::integer), 0)::integer AS root_folder_id,
  COALESCE((SELECT id FROM quality_profiles
    WHERE media_kind = sqlc.arg(kind)::media_kind
    ORDER BY (id = sqlc.arg(quality_profile_id)::integer) DESC, name
    LIMIT 1), 0)::integer AS quality_profile_id;

-- name: LibraryFileCatalogued :one
SELECT (EXISTS (SELECT 1 FROM media_files f WHERE f.path = sqlc.arg(path)::text)
    OR EXISTS (SELECT 1 FROM subtitle_files s WHERE s.path = sqlc.arg(path)::text))::boolean AS catalogued;

-- name: SupportedLanguage :one
SELECT sqlc.arg(code)::text = ANY(enum_range(NULL::language)::text[]);

-- name: TitleIDs :many
SELECT id, tmdb_id FROM movies WHERE sqlc.arg(kind)::media_kind = 'movie' AND tmdb_id = ANY(sqlc.arg(tmdb_ids)::integer[])
UNION ALL
SELECT id, tmdb_id FROM series WHERE sqlc.arg(kind)::media_kind = 'series' AND tmdb_id = ANY(sqlc.arg(tmdb_ids)::integer[]);

-- name: InsertMovie :one
INSERT INTO movies (tmdb_id, imdb_id, title, clean_title, year, overview, poster_path, runtime_minutes,
  original_language, in_cinemas_on, digital_release_on, physical_release_on, path, minimum_availability,
  quality_profile_id, added_at, refreshed_at, tmdb_rating, tmdb_votes, metadata_language)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16, $17, $18, $19)
RETURNING id;

-- name: InsertSeries :one
INSERT INTO series (tmdb_id, tvdb_id, imdb_id, title, clean_title, year, overview, poster_path, runtime_minutes,
  original_language, status, series_type, path, season_folder, quality_profile_id, added_at, refreshed_at, tmdb_rating, tmdb_votes,
  metadata_language)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $16, $17, $18, $19)
RETURNING id;

-- name: UpsertMovieOverviews :exec
INSERT INTO movie_overviews (movie_id, locale, overview)
SELECT sqlc.arg(id), unnest(sqlc.arg(locales)::text[])::interface_locale, unnest(sqlc.arg(overviews)::text[])
ON CONFLICT (movie_id, locale) DO UPDATE SET overview = EXCLUDED.overview;

-- name: UpsertSeriesOverviews :exec
INSERT INTO series_overviews (series_id, locale, overview)
SELECT sqlc.arg(id), unnest(sqlc.arg(locales)::text[])::interface_locale, unnest(sqlc.arg(overviews)::text[])
ON CONFLICT (series_id, locale) DO UPDATE SET overview = EXCLUDED.overview;

-- name: ReplaceMovieAlternateTitles :exec
WITH incoming AS (
  SELECT unnest(sqlc.arg(clean_titles)::text[]) AS clean_title, unnest(sqlc.arg(titles)::text[]) AS title
), deleted AS (
  DELETE FROM movie_alternate_titles a
  WHERE a.movie_id = sqlc.arg(id) AND NOT EXISTS (SELECT 1 FROM incoming i WHERE i.clean_title = a.clean_title)
)
INSERT INTO movie_alternate_titles (movie_id, clean_title, title)
SELECT sqlc.arg(id), clean_title, title FROM incoming
ON CONFLICT (movie_id, clean_title) DO UPDATE SET title = EXCLUDED.title;

-- name: ReplaceSeriesAlternateTitles :exec
WITH incoming AS (
  SELECT unnest(sqlc.arg(clean_titles)::text[]) AS clean_title, unnest(sqlc.arg(titles)::text[]) AS title
), deleted AS (
  DELETE FROM series_alternate_titles a
  WHERE a.series_id = sqlc.arg(id) AND NOT EXISTS (SELECT 1 FROM incoming i WHERE i.clean_title = a.clean_title)
)
INSERT INTO series_alternate_titles (series_id, clean_title, title)
SELECT sqlc.arg(id), clean_title, title FROM incoming
ON CONFLICT (series_id, clean_title) DO UPDATE SET title = EXCLUDED.title;

-- name: InsertSeason :exec
INSERT INTO seasons (series_id, season_number, selected) VALUES ($1, $2, $3);

-- name: InsertEpisode :exec
INSERT INTO episodes (series_id, season_number, episode_number, tvdb_id, absolute_number, title, overview, aired_at, runtime_minutes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListRefreshTitles :many
SELECT 'movie'::media_kind AS kind, id FROM movies
UNION ALL
SELECT 'series'::media_kind AS kind, id FROM series
ORDER BY kind, id;

-- name: ReadMovieForRefresh :one
SELECT tmdb_id, refreshed_at, digital_release_on, physical_release_on, original_language, original_language_override,
  metadata_language,
  ((SELECT count(*) FROM movie_overviews WHERE movie_id = m.id) < cardinality(enum_range(NULL::interface_locale)))::boolean AS missing_overviews
FROM movies m WHERE m.id = $1;

-- name: ReadSeriesForRefresh :one
SELECT tmdb_id, tvdb_id, refreshed_at, status, original_language, original_language_override, metadata_language,
  (SELECT max(aired_at) FROM episodes WHERE series_id = s.id AND aired_at <= sqlc.arg(as_of)::timestamptz)::timestamptz AS last_aired_at,
  ((SELECT count(*) FROM series_overviews WHERE series_id = s.id) < cardinality(enum_range(NULL::interface_locale)))::boolean AS missing_overviews
FROM series s WHERE s.id = sqlc.arg(id);

-- name: UpdateMovieMetadata :exec
UPDATE movies SET imdb_id = $2, title = $3, clean_title = $4, year = $5, overview = $6, poster_path = $7,
  runtime_minutes = $8, original_language = $9, in_cinemas_on = $10, digital_release_on = $11,
  physical_release_on = $12, refreshed_at = $13, tmdb_rating = $14, tmdb_votes = $15, metadata_language = $16
WHERE id = $1;

-- name: UpdateSeriesMetadata :exec
UPDATE series SET imdb_id = $2, title = $3, clean_title = $4, year = $5, overview = $6, poster_path = $7,
  runtime_minutes = $8, original_language = $9, status = $10, refreshed_at = $11, tmdb_rating = $12, tmdb_votes = $13,
  metadata_language = $14
WHERE id = $1;

-- name: ListSeriesSeasons :many
SELECT season_number, selected FROM seasons WHERE series_id = $1 ORDER BY season_number;

-- name: ListEpisodesForRefresh :many
SELECT id, tvdb_id, season_number, episode_number, media_file_id FROM episodes WHERE series_id = $1
ORDER BY season_number, episode_number;

-- name: DeleteEpisodes :exec
DELETE FROM episodes WHERE id = ANY(sqlc.arg(ids)::integer[]);

-- name: ReserveEpisodeNumber :exec
UPDATE episodes SET episode_number = $2 WHERE id = $1;

-- name: UpdateEpisodeMetadata :exec
UPDATE episodes SET season_number = $2, episode_number = $3, absolute_number = $4, title = $5,
  overview = $6, aired_at = $7, runtime_minutes = $8
WHERE id = $1;

-- name: DeleteUnlistedEmptySeasons :exec
DELETE FROM seasons s WHERE s.series_id = $1 AND NOT (s.season_number = ANY(sqlc.arg(season_numbers)::integer[]))
  AND NOT EXISTS (SELECT 1 FROM episodes e WHERE (e.series_id, e.season_number) = (s.series_id, s.season_number));

-- name: ReadRootFolder :one
SELECT id, media_kind, path FROM root_folders WHERE id = $1;

-- name: QualityProfileExists :one
SELECT EXISTS (SELECT 1 FROM quality_profiles WHERE id = $1 AND media_kind = $2);

-- name: FindScanMovie :one
SELECT id, path FROM movies WHERE path = $1 OR tmdb_id = $2
ORDER BY (path = $1) DESC LIMIT 1;

-- name: FindScanSeries :one
SELECT id, path, series_type FROM series WHERE path = $1 OR tmdb_id = $2
ORDER BY (path = $1) DESC LIMIT 1;

-- name: ListScanTitles :many
SELECT id, path FROM movies WHERE sqlc.arg(kind)::media_kind = 'movie' AND regexp_replace(path, '/[^/]+$', '') = rtrim(sqlc.arg(root_path)::text, '/')
UNION ALL
SELECT id, path FROM series WHERE sqlc.arg(kind)::media_kind = 'series' AND regexp_replace(path, '/[^/]+$', '') = rtrim(sqlc.arg(root_path)::text, '/')
ORDER BY path;

-- name: MoveScannedMovie :exec
UPDATE movies SET path = $2 WHERE id = $1;

-- name: MoveScannedSeries :exec
UPDATE series SET path = $2 WHERE id = $1;

-- name: DeleteTitleFiles :exec
DELETE FROM media_files WHERE movie_id = sqlc.narg(movie_id) OR series_id = sqlc.narg(series_id);

-- name: ListScanFiles :many
SELECT id, path, size_bytes, modified_at, (media_info IS NOT NULL)::boolean AS probed FROM media_files
WHERE movie_id = sqlc.narg(movie_id) OR series_id = sqlc.narg(series_id) ORDER BY path;

-- name: ListScanEpisodes :many
SELECT id, season_number, episode_number, absolute_number, aired_at, media_file_id FROM episodes WHERE series_id = $1
ORDER BY season_number, episode_number;

-- name: DeleteScanFiles :exec
DELETE FROM media_files WHERE id = ANY(sqlc.arg(ids)::integer[]);

-- name: InsertScanFile :one
INSERT INTO media_files (movie_id, series_id, path, size_bytes, modified_at, quality, quality_revision,
  release_group, edition, added_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id;

-- name: AttachScanFile :exec
UPDATE episodes SET media_file_id = $1 WHERE id = ANY(sqlc.arg(episode_ids)::integer[]);

-- name: SelectScannedSeasons :exec
UPDATE seasons s SET selected = true WHERE s.series_id = $1 AND season_number > 0 AND NOT selected
AND EXISTS (SELECT 1 FROM episodes e WHERE e.series_id = s.series_id AND e.season_number = s.season_number AND e.media_file_id IS NOT NULL);

-- name: ListScanSidecars :many
SELECT s.id, s.media_file_id, s.path, s.size_bytes, s.modified_at, s.device, s.inode FROM subtitle_files s
JOIN media_files f ON f.id = s.media_file_id WHERE f.movie_id = sqlc.narg(movie_id) OR f.series_id = sqlc.narg(series_id)
ORDER BY s.path;

-- name: DeleteScanSidecar :exec
DELETE FROM subtitle_files WHERE id = $1;

-- name: UpdateScanSidecarStat :exec
UPDATE subtitle_files SET size_bytes = $2, modified_at = $3, device = $4, inode = $5,
  origin = CASE WHEN origin = 'provider' THEN 'external'::subtitle_origin ELSE origin END,
  provider = NULL, provider_subtitle_id = NULL, verdict = NULL
WHERE id = $1;

-- name: InsertScanSidecar :exec
INSERT INTO subtitle_files (media_file_id, path, language, forced, hearing_impaired, origin, size_bytes, modified_at, added_at, device, inode)
VALUES ($1,$2,$3,$4,$5,'external',$6,$7,$8,$9,$10);

-- name: ScanProbePending :one
SELECT EXISTS (SELECT 1 FROM media_files WHERE id = $1 AND path = $2 AND size_bytes = $3 AND modified_at = $4 AND media_info IS NULL);

-- name: SaveScanProbe :exec
UPDATE media_files SET media_info = $1 WHERE id = $2 AND path = $3 AND size_bytes = $4 AND modified_at = $5 AND media_info IS NULL;

-- name: SetSelectedSeasons :exec
UPDATE seasons SET selected = sqlc.arg(selected)::boolean
WHERE series_id = sqlc.arg(series_id) AND season_number = ANY(sqlc.arg(season_numbers)::integer[])
  AND selected IS DISTINCT FROM sqlc.arg(selected);

-- name: TVDBSeriesExists :one
SELECT EXISTS (SELECT 1 FROM series WHERE tvdb_id = $1);

-- name: ReadTitlePath :one
SELECT m.path FROM movies m WHERE sqlc.arg(kind)::media_kind = 'movie' AND m.id = sqlc.arg(title_id)::integer
UNION ALL
SELECT s.path FROM series s WHERE sqlc.arg(kind)::media_kind = 'series' AND s.id = sqlc.arg(title_id)::integer;

-- name: DeleteLibraryMovies :exec
DELETE FROM movies WHERE id = ANY(sqlc.arg(ids)::integer[]);

-- name: DeleteLibrarySeries :exec
DELETE FROM series WHERE id = ANY(sqlc.arg(ids)::integer[]);

-- name: DeleteLibraryRoot :exec
DELETE FROM root_folders WHERE id = $1;

-- name: ListCatalogMovies :many
SELECT sqlc.embed(m), (f.id IS NOT NULL)::boolean AS has_file,
  (CASE WHEN sqlc.narg(title_id)::integer IS NOT NULL OR sqlc.narg(tmdb_ids)::integer[] IS NOT NULL
    THEN (SELECT jsonb_object_agg(locale, overview) FROM movie_overviews WHERE movie_id = m.id) END)::jsonb AS overviews
FROM movies m LEFT JOIN media_files f ON m.id = f.movie_id
WHERE (sqlc.narg(title_id)::integer IS NULL OR m.id = sqlc.narg(title_id)::integer)
  AND (sqlc.narg(tmdb_ids)::integer[] IS NULL OR m.tmdb_id = ANY(sqlc.narg(tmdb_ids)::integer[]))
ORDER BY m.title, m.id;

-- name: ListCatalogSeries :many
WITH coverage AS (
  SELECT e.series_id, count(*) AS aired, count(e.media_file_id) AS with_file
  FROM episodes e JOIN seasons wanted ON (e.series_id, e.season_number) = (wanted.series_id, wanted.season_number)
  JOIN series show ON show.id = e.series_id
  WHERE wanted.selected AND e.aired_at <= sqlc.arg(as_of)::timestamptz
    AND (sqlc.narg(title_id)::integer IS NULL OR e.series_id = sqlc.narg(title_id)::integer)
    AND (sqlc.narg(tmdb_ids)::integer[] IS NULL OR show.tmdb_id = ANY(sqlc.narg(tmdb_ids)::integer[]))
  GROUP BY e.series_id
)
SELECT sqlc.embed(sh), COALESCE(c.aired, 0)::bigint AS aired, COALESCE(c.with_file, 0)::bigint AS with_file,
  (CASE WHEN sqlc.narg(title_id)::integer IS NOT NULL OR sqlc.narg(tmdb_ids)::integer[] IS NOT NULL
    THEN (SELECT jsonb_object_agg(locale, overview) FROM series_overviews WHERE series_id = sh.id) END)::jsonb AS overviews
FROM series sh LEFT JOIN coverage c ON sh.id = c.series_id
WHERE (sqlc.narg(title_id)::integer IS NULL OR sh.id = sqlc.narg(title_id)::integer)
  AND (sqlc.narg(tmdb_ids)::integer[] IS NULL OR sh.tmdb_id = ANY(sqlc.narg(tmdb_ids)::integer[]))
ORDER BY sh.title, sh.id;

-- name: ListTitleFiles :many
WITH title_files AS (
  SELECT 'movie'::media_kind AS kind, m.id, m.tmdb_id, 0::integer AS tvdb_id,
    COALESCE(m.original_language_override, m.original_language)::text AS original_language, m.path,
    f.id AS file_id, f.path AS file_path, f.size_bytes, f.modified_at, f.added_at
  FROM movies m LEFT JOIN media_files f ON f.movie_id = m.id
  UNION ALL
  SELECT 'series'::media_kind, s.id, s.tmdb_id, s.tvdb_id,
    COALESCE(s.original_language_override, s.original_language)::text, s.path,
    f.id, f.path, f.size_bytes, f.modified_at, f.added_at
  FROM series s LEFT JOIN media_files f ON f.series_id = s.id
), sidecars AS (
  SELECT media_file_id, max(added_at)::timestamptz AS added_at FROM subtitle_files GROUP BY media_file_id
)
SELECT t.*, s.added_at AS sidecar_added_at
FROM title_files t LEFT JOIN sidecars s ON s.media_file_id = t.file_id
ORDER BY t.kind, t.id, t.file_id;

-- name: ListCatalogSeasonSummaries :many
SELECT s.season_number, s.selected, count(e.id)::integer AS episode_count,
       min(e.aired_at) FILTER (WHERE e.aired_at > sqlc.arg(as_of)::timestamptz)::timestamptz AS next_air_date,
       count(e.id) FILTER (WHERE e.aired_at <= sqlc.arg(as_of)::timestamptz) AS aired,
       count(e.media_file_id) FILTER (WHERE e.aired_at <= sqlc.arg(as_of)::timestamptz) AS with_file
FROM seasons s LEFT JOIN episodes e USING (series_id, season_number)
WHERE s.series_id = sqlc.arg(series_id)
GROUP BY s.season_number, s.selected ORDER BY s.season_number;

-- name: ListCatalogEpisodes :many
SELECT * FROM episodes WHERE series_id = $1 ORDER BY season_number, episode_number;

-- name: ListCatalogFiles :many
SELECT * FROM media_files
WHERE movie_id = sqlc.narg(movie_id) OR series_id = sqlc.narg(series_id) OR id = sqlc.narg(file_id)
ORDER BY path;

-- name: ListCatalogSubtitles :many
SELECT s.* FROM subtitle_files s JOIN media_files f ON f.id = s.media_file_id
WHERE f.movie_id = sqlc.narg(movie_id) OR f.series_id = sqlc.narg(series_id) OR f.id = sqlc.narg(file_id)
ORDER BY s.path;

-- name: ListTitleIssues :many
SELECT * FROM issues
WHERE (source = 'library.scan' AND scope <> 'run'
       AND (subject = sqlc.arg(path)::text OR starts_with(subject, sqlc.arg(path)::text || '/')))
   OR (source IN ('library.refresh', 'library.remove_season') AND scope = sqlc.arg(title_scope)::text)
ORDER BY first_seen_at DESC, id DESC;

-- name: ReadQualityProfileKind :one
SELECT media_kind FROM quality_profiles WHERE id = $1;

-- name: UpdateCatalogMovie :one
UPDATE movies m SET quality_profile_id = $2, minimum_availability = $3, original_language_override = sqlc.narg(original_language_override)
FROM movies old WHERE m.id = $1 AND old.id = m.id
RETURNING (COALESCE(old.original_language_override, old.original_language) <> COALESCE(m.original_language_override, m.original_language))::boolean AS language_changed;

-- name: UpdateCatalogSeries :one
UPDATE series s SET quality_profile_id = $2, series_type = $3, original_language_override = sqlc.narg(original_language_override)
FROM series old WHERE s.id = $1 AND old.id = s.id
RETURNING (COALESCE(old.original_language_override, old.original_language) <> COALESCE(s.original_language_override, s.original_language))::boolean AS language_changed;

-- name: CountLibraryOverview :one
SELECT (SELECT count(*) FROM movies)::integer AS movie_count,
       (SELECT count(*) FROM series)::integer AS series_count,
       (SELECT count(*) FROM episodes WHERE media_file_id IS NOT NULL)::integer AS episode_count;

-- name: ListRecentTitles :many
SELECT kind, id, tmdb_id, title, year, poster_path, added_at FROM (
  SELECT 'movie'::media_kind AS kind, id, tmdb_id, title, year, poster_path, added_at FROM movies
  UNION ALL
  SELECT 'series'::media_kind, id, tmdb_id, title, year, poster_path, added_at FROM series
) titles
ORDER BY added_at DESC, kind, id
LIMIT 12;

-- name: RetireImportedFile :execrows
DELETE FROM media_files f
WHERE f.id = sqlc.arg(file_id) AND (f.movie_id = sqlc.arg(movie_id)::integer OR f.series_id = sqlc.arg(series_id)::integer)
  AND NOT EXISTS (SELECT FROM episodes e WHERE e.media_file_id = f.id AND e.id <> sqlc.arg(episode_id));

-- name: InsertImportedFile :one
INSERT INTO media_files (movie_id, series_id, path, size_bytes, modified_at, quality, quality_revision,
  edition, release_group, scene_name, media_info, added_at, transcode_pending)
VALUES (nullif(sqlc.arg(movie_id)::integer, 0), nullif(sqlc.arg(series_id)::integer, 0), sqlc.arg(path),
  sqlc.arg(size_bytes), sqlc.arg(modified_at), sqlc.arg(quality), sqlc.arg(quality_revision),
  sqlc.narg(edition), sqlc.narg(release_group), sqlc.narg(scene_name), sqlc.arg(media_info)::text, now(), false)
RETURNING id;

-- name: AttachImportedEpisodeFile :execrows
UPDATE episodes SET media_file_id = sqlc.arg(file_id)::integer
WHERE id = sqlc.arg(episode_id) AND series_id = sqlc.arg(series_id);

-- name: InsertImportedSubtitle :exec
INSERT INTO subtitle_files (media_file_id, path, language, forced, hearing_impaired, origin,
  size_bytes, modified_at, added_at, device, inode)
VALUES (sqlc.arg(media_file_id), sqlc.arg(path), sqlc.arg(language), sqlc.arg(forced), sqlc.arg(hearing_impaired),
  sqlc.arg(origin), sqlc.arg(size_bytes), sqlc.arg(modified_at), now(), sqlc.narg(device), sqlc.narg(inode));

-- name: ReservePublication :one
INSERT INTO file_publications (root_folder_id, manifest) VALUES (sqlc.arg(root_folder_id), '{}') RETURNING id;

-- name: ReleasePublicationReservation :exec
DELETE FROM file_publications WHERE id = sqlc.arg(publication_id) AND phase = 'staging';

-- name: HasPublication :one
SELECT EXISTS (SELECT FROM file_publications WHERE root_folder_id = sqlc.arg(root_folder_id)
  AND (sqlc.arg(title_dir)::text = '' OR manifest::jsonb->>'TitleDir' = sqlc.arg(title_dir)));

-- name: SetPublicationPhase :execrows
UPDATE file_publications SET manifest = sqlc.arg(manifest), phase = sqlc.arg(phase) WHERE id = sqlc.arg(publication_id);

-- name: LockPublication :one
SELECT phase, manifest FROM file_publications WHERE id = sqlc.arg(publication_id) FOR UPDATE;

-- name: DeletePublication :exec
DELETE FROM file_publications WHERE id = sqlc.arg(publication_id);

-- name: ReadPublicationReservation :one
SELECT p.manifest FROM file_publications p JOIN root_folders r ON r.id = p.root_folder_id
WHERE p.id = sqlc.arg(publication_id) AND p.phase = 'staging' AND r.id = sqlc.arg(root_folder_id)
  AND r.path = sqlc.arg(root_path) AND r.media_kind = sqlc.arg(media_kind)
  AND NOT EXISTS (SELECT FROM file_publications other WHERE other.root_folder_id = r.id AND other.id <> p.id
    AND other.manifest::jsonb->>'TitleDir' = p.manifest::jsonb->>'TitleDir');

-- name: CommitPublication :execrows
UPDATE file_publications SET phase = 'committed' WHERE id = sqlc.arg(publication_id) AND phase = 'prepared';

-- name: ListPendingPublications :many
SELECT p.id AS publication_id, r.id AS root_folder_id, r.media_kind, r.path
FROM file_publications p JOIN root_folders r ON r.id = p.root_folder_id ORDER BY p.id;

-- name: MatchesPublicationMount :one
SELECT NOT EXISTS (SELECT FROM file_publications WHERE root_folder_id = sqlc.arg(root_folder_id)
  AND ((manifest::jsonb->>'RootDevice') IS DISTINCT FROM sqlc.arg(device)::text
    OR (manifest::jsonb->>'RootInode') IS DISTINCT FROM sqlc.arg(inode)::text));

-- name: ReadSubtitleEpisode :one
SELECT s.id AS series_id, s.path, s.title, s.tmdb_id, s.tvdb_id, s.imdb_id, s.year,
  COALESCE(s.original_language_override, s.original_language) AS original_language,
  e.id AS episode_id, e.season_number, e.episode_number
FROM episodes e JOIN series s ON s.id = e.series_id JOIN media_files f ON f.id = e.media_file_id AND f.series_id = s.id
WHERE s.id = sqlc.arg(series_id) AND e.media_file_id = sqlc.arg(media_file_id)::integer
  AND NOT EXISTS (SELECT FROM episodes other WHERE other.media_file_id = e.media_file_id AND other.id <> e.id);

-- name: ListTranscodeFiles :many
SELECT f.id, f.path, f.size_bytes, f.modified_at, f.media_info::text AS media_info,
  COALESCE(m.original_language_override, m.original_language, s.original_language_override, s.original_language)::text AS original_language,
  COALESCE(m.path, s.path)::text AS title_path, r.id AS root_id, r.path AS root_path
FROM media_files f
LEFT JOIN movies m ON m.id = f.movie_id LEFT JOIN series s ON s.id = f.series_id
JOIN root_folders r ON regexp_replace(COALESCE(m.path, s.path), '/[^/]+$', '') = rtrim(r.path, '/')
  AND ((m.id IS NOT NULL AND r.media_kind = 'movie') OR (s.id IS NOT NULL AND r.media_kind = 'series'))
WHERE f.media_info IS NOT NULL ORDER BY f.id;

-- name: ReadTranscodeFile :one
SELECT f.id, f.path, f.size_bytes, f.modified_at, f.media_info::text AS media_info,
  COALESCE(m.original_language_override, m.original_language, s.original_language_override, s.original_language)::text AS original_language,
  COALESCE(m.path, s.path)::text AS title_path, r.id AS root_id, r.path AS root_path
FROM media_files f
LEFT JOIN movies m ON m.id = f.movie_id LEFT JOIN series s ON s.id = f.series_id
JOIN root_folders r ON regexp_replace(COALESCE(m.path, s.path), '/[^/]+$', '') = rtrim(r.path, '/')
  AND ((m.id IS NOT NULL AND r.media_kind = 'movie') OR (s.id IS NOT NULL AND r.media_kind = 'series'))
WHERE f.media_info IS NOT NULL AND f.id = sqlc.arg(file_id);

-- name: MediaFileExists :one
SELECT EXISTS (SELECT FROM media_files WHERE id = sqlc.arg(file_id));

-- name: UpsertTranscodeSubtitle :execrows
INSERT INTO subtitle_files (media_file_id, path, language, forced, hearing_impaired, origin,
  size_bytes, modified_at, added_at, device, inode)
VALUES (sqlc.arg(media_file_id), sqlc.arg(path), sqlc.arg(language), sqlc.arg(forced), sqlc.arg(hearing_impaired),
  'extracted', sqlc.arg(size_bytes), sqlc.arg(modified_at), now(), sqlc.narg(device), sqlc.narg(inode))
ON CONFLICT (path) DO UPDATE SET language = EXCLUDED.language, forced = EXCLUDED.forced,
  hearing_impaired = EXCLUDED.hearing_impaired, origin = 'extracted', size_bytes = EXCLUDED.size_bytes,
  modified_at = EXCLUDED.modified_at, device = EXCLUDED.device, inode = EXCLUDED.inode,
  provider = NULL, provider_subtitle_id = NULL, verdict = NULL
WHERE subtitle_files.media_file_id = EXCLUDED.media_file_id;

-- name: SetTranscodePending :exec
UPDATE media_files SET transcode_pending = sqlc.arg(pending)
WHERE id = sqlc.arg(file_id) AND transcode_pending <> sqlc.arg(pending);

-- name: ReadTranscodeSubtitle :one
SELECT media_file_id, size_bytes, modified_at, device, inode FROM subtitle_files WHERE path = sqlc.arg(path);

-- name: UpdateTranscodedFile :one
UPDATE media_files SET path = sqlc.arg(path), size_bytes = sqlc.arg(size_bytes), modified_at = sqlc.arg(modified_at),
  media_info = sqlc.arg(media_info)::text, transcode_pending = false
WHERE id = sqlc.arg(file_id) AND path = sqlc.arg(old_path) AND size_bytes = sqlc.arg(old_size_bytes)
  AND modified_at = sqlc.arg(old_modified_at)
RETURNING id;
