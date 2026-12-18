package subtitles

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// MissingFile identifies the current file card for a missing full subtitle.
type MissingFile struct {
	Kind                        library.MediaKind
	TMDBID, MediaFileID         int32
	Title                       string
	SeasonNumber, EpisodeNumber int32
	Languages                   []string
}

// ListMissing includes dismissed issues until their wants are resolved.
// Its subject expression must stay in sync with sidecarPath.
func (s *Service) ListMissing(ctx context.Context) ([]MissingFile, error) {
	rows, err := s.pool.Query(ctx, `SELECT CASE WHEN m.id IS NULL THEN 'series' ELSE 'movie' END,
		coalesce(m.tmdb_id, s.tmdb_id), f.id, coalesce(m.title, s.title), coalesce(e.season_number, 0), coalesce(e.episode_number, 0),
		array_agg(i.params->>'language' ORDER BY i.params->>'language')
		FROM issues i JOIN media_files f ON f.id::text=i.params->>'media_file_id'
			AND i.subject=regexp_replace(f.path, '\.[^./]*$', '')||'.'||(i.params->>'language')||'.srt'
		LEFT JOIN movies m ON m.id=f.movie_id
		LEFT JOIN series s ON s.id=f.series_id
		LEFT JOIN episodes e ON e.media_file_id=f.id AND e.series_id=s.id
		WHERE i.source='subtitles.search' AND i.reason='missing_subtitle'
		AND (i.scope='movie/'||m.id OR (i.scope='series/'||s.id AND e.id IS NOT NULL
			AND NOT EXISTS (SELECT FROM episodes other WHERE other.media_file_id=f.id AND other.id<>e.id)))
		GROUP BY 1, 2, 3, 4, 5, 6
		ORDER BY 4, 5, 6, 3`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[MissingFile])
}
