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
-- The subject expression must stay in sync with sidecarPath.
SELECT CASE WHEN m.id IS NULL THEN 'series' ELSE 'movie' END::text AS kind,
  coalesce(m.tmdb_id, s.tmdb_id)::integer AS tmdb_id, f.id AS media_file_id, coalesce(m.title, s.title)::text AS title,
  coalesce(e.season_number, 0)::integer AS season_number, coalesce(e.episode_number, 0)::integer AS episode_number,
  array_agg(i.params->>'language' ORDER BY i.params->>'language')::text[] AS languages
FROM issues i JOIN media_files f ON f.id::text=i.params->>'media_file_id'
  AND i.subject=regexp_replace(f.path, '\.[^./]*$', '')||'.'||(i.params->>'language')||'.srt'
LEFT JOIN movies m ON m.id=f.movie_id
LEFT JOIN series s ON s.id=f.series_id
LEFT JOIN episodes e ON e.media_file_id=f.id AND e.series_id=s.id
WHERE i.source='subtitles.search' AND i.reason='missing_subtitle'
  AND (i.scope='movie/'||m.id OR (i.scope='series/'||s.id AND e.id IS NOT NULL
    AND NOT EXISTS (SELECT FROM episodes other WHERE other.media_file_id=f.id AND other.id<>e.id)))
GROUP BY 1, 2, 3, 4, 5, 6
ORDER BY 4, 5, 6, 3;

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

-- name: TranslationIssue :one
SELECT id, first_seen_at FROM issues
WHERE source='subtitles.search' AND scope=sqlc.arg(scope) AND subject=sqlc.arg(subject) AND reason='missing_subtitle'
  AND params->>'language'=sqlc.arg(language)::text AND params->>'media_file_id'=sqlc.arg(media_file_id)::text AND params->>'alert'='false';

-- name: WasTranslated :one
SELECT EXISTS(SELECT FROM history WHERE event='subtitle_translated' AND data::jsonb @> jsonb_build_object('media_file_id',sqlc.arg(media_file_id)::int,'language',sqlc.arg(language)::text));

-- name: MarkTranslationAlert :exec
UPDATE issues SET params=jsonb_set(params, '{alert}', '"true"')
WHERE id=sqlc.arg(id) AND first_seen_at=sqlc.arg(first_seen_at) AND params->>'language'=sqlc.arg(language)::text
  AND params->>'media_file_id'=sqlc.arg(media_file_id)::text AND params->>'alert'='false';
