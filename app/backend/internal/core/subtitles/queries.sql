-- name: SubtitleBlocked :one
SELECT EXISTS(SELECT FROM subtitle_blocklist WHERE provider=sqlc.arg(provider) AND provider_subtitle_id=sqlc.arg(provider_subtitle_id));

-- name: InstallSubtitle :one
INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,verdict,provider,provider_subtitle_id,device,inode,size_bytes,modified_at,added_at)
VALUES (sqlc.arg(media_file_id),sqlc.arg(path),sqlc.arg(language),sqlc.arg(forced),sqlc.arg(hearing_impaired),sqlc.arg(origin),
  NULLIF(sqlc.arg(verdict)::text,'')::subtitle_verdict,NULLIF(sqlc.arg(provider)::text,'')::subtitle_provider_kind,
  NULLIF(sqlc.arg(provider_subtitle_id)::text,''),sqlc.arg(device)::bigint,sqlc.arg(inode)::bigint,sqlc.arg(size_bytes),sqlc.arg(modified_at),now())
ON CONFLICT (path) DO UPDATE SET language=excluded.language, forced=excluded.forced, hearing_impaired=excluded.hearing_impaired,
  origin=excluded.origin, verdict=excluded.verdict, provider=excluded.provider, provider_subtitle_id=excluded.provider_subtitle_id,
  device=excluded.device,inode=excluded.inode,size_bytes=excluded.size_bytes,modified_at=excluded.modified_at,added_at=excluded.added_at
WHERE subtitle_files.media_file_id=excluded.media_file_id AND subtitle_files.verdict='invalid' RETURNING id;

-- name: ScopeIssues :many
SELECT id,source,subject,reason,params,first_seen_at FROM issues WHERE scope=$1 AND source IN ('subtitles.search','subtitles.check');

-- name: OrphanScopes :many
SELECT DISTINCT scope FROM issues i WHERE source IN ('subtitles.search','subtitles.check') AND scope <> 'run'
  AND NOT EXISTS(SELECT FROM movies WHERE 'movie/'||id=i.scope)
  AND NOT EXISTS(SELECT FROM series WHERE 'series/'||id=i.scope);

-- name: MediaOwner :one
SELECT CASE WHEN movie_id IS NOT NULL THEN 'movie' ELSE 'series' END::text AS kind,coalesce(movie_id,series_id)::integer AS owner_id,id AS media_file_id
FROM media_files WHERE id=coalesce(nullif(sqlc.arg(media_file_id)::integer,0),(SELECT media_file_id FROM subtitle_files WHERE id=sqlc.arg(subtitle_file_id)::integer));

-- name: ListMissing :many
-- Full wants, their sidecar matches and readiness must stay in sync with Wanted, Missing and Ready.
SELECT * FROM (
  SELECT CASE WHEN m.id IS NULL THEN 'series' ELSE 'movie' END::text AS kind,
    coalesce(m.tmdb_id, s.tmdb_id)::integer AS tmdb_id, f.id AS media_file_id, coalesce(m.title, s.title)::text AS title,
    coalesce(e.season_number, 0)::integer AS season_number, coalesce(e.episode_number, 0)::integer AS episode_number,
    ARRAY(SELECT DISTINCT want FROM unnest(ARRAY[sqlc.arg(foreign_language)::text, sqlc.arg(native_language)::text]) want
      WHERE NOT EXISTS (SELECT FROM subtitle_files sf WHERE sf.media_file_id=f.id AND sf.language::text=want
        AND NOT sf.forced AND sf.verdict IS DISTINCT FROM 'invalid')
      ORDER BY want)::text[] AS languages
  FROM media_files f
  LEFT JOIN movies m ON m.id=f.movie_id
  LEFT JOIN series s ON s.id=f.series_id
  LEFT JOIN episodes e ON e.media_file_id=f.id AND e.series_id=s.id
  WHERE f.media_info IS NOT NULL AND NOT f.transcode_pending
    AND coalesce(m.original_language_override, m.original_language, s.original_language_override, s.original_language)::text <> sqlc.arg(native_language)::text
    AND (m.id IS NOT NULL OR (e.id IS NOT NULL AND NOT EXISTS (SELECT FROM episodes other WHERE other.media_file_id=f.id AND other.id<>e.id)))
) files
WHERE cardinality(languages) > 0
ORDER BY title, season_number, episode_number, media_file_id;

-- name: DeleteSubtitle :execrows
DELETE FROM subtitle_files WHERE id=sqlc.arg(id) AND media_file_id=sqlc.arg(media_file_id);

-- name: InsertHistoryEvent :exec
INSERT INTO history(occurred_at,event,movie_id,series_id,episode_id,source_title,data)
VALUES(now(),sqlc.arg(event),nullif(sqlc.arg(movie_id)::int,0),nullif(sqlc.arg(series_id)::int,0),nullif(sqlc.arg(episode_id)::int,0),sqlc.arg(source_title),sqlc.arg(data));

-- name: InsertBlocklistEntry :execrows
INSERT INTO subtitle_blocklist(provider,provider_subtitle_id,movie_id,series_id,language,title,blocked_at)
VALUES(sqlc.arg(provider),sqlc.arg(provider_subtitle_id),nullif(sqlc.arg(movie_id)::int,0),nullif(sqlc.arg(series_id)::int,0),sqlc.arg(language),sqlc.arg(title),now())
ON CONFLICT DO NOTHING;

-- name: UpdateSubtitleVerdict :execrows
UPDATE subtitle_files SET verdict=sqlc.arg(verdict)::subtitle_verdict,device=sqlc.arg(device)::bigint,inode=sqlc.arg(inode)::bigint,
  size_bytes=sqlc.arg(size_bytes),modified_at=sqlc.arg(modified_at),origin=sqlc.arg(origin),
  provider=NULLIF(sqlc.arg(provider)::text,'')::subtitle_provider_kind,provider_subtitle_id=NULLIF(sqlc.arg(provider_subtitle_id)::text,'')
WHERE id=sqlc.arg(id) AND media_file_id=sqlc.arg(media_file_id);

-- name: ListTitles :many
SELECT 'movie'::text AS kind,id FROM movies UNION ALL SELECT 'series',id FROM series ORDER BY kind,id;

-- name: MissingIssueOpen :one
SELECT EXISTS(SELECT FROM issues
WHERE source='subtitles.search' AND scope=sqlc.arg(scope) AND subject=sqlc.arg(subject) AND reason='missing_subtitle'
  AND params->>'language'=sqlc.arg(language)::text AND params->>'media_file_id'=sqlc.arg(media_file_id)::text);

-- name: OpenMissingIssue :exec
-- A row left for another file is a new problem.
INSERT INTO issues(source,scope,subject,reason,params,first_seen_at)
VALUES ('subtitles.search',sqlc.arg(scope),sqlc.arg(subject),'missing_subtitle',sqlc.arg(params),now())
ON CONFLICT (source,scope,subject) DO UPDATE SET reason=excluded.reason,params=excluded.params,
  first_seen_at=excluded.first_seen_at,dismissed_at=NULL,notified_at=NULL;

-- name: WasTranslated :one
SELECT EXISTS(SELECT FROM history WHERE event='subtitle_translated' AND data::jsonb @> jsonb_build_object('media_file_id',sqlc.arg(media_file_id)::int,'language',sqlc.arg(language)::text));
