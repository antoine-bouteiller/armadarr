package subtitles

import (
	"context"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/internal/sqlc"
)

// MissingFile identifies the current file card for a missing full subtitle.
type MissingFile struct {
	Kind                        library.MediaKind
	TMDBID, MediaFileID         int32
	Title                       string
	SeasonNumber, EpisodeNumber int32
	Languages                   []string
}

// ListMissing returns every ready file with missing full wants, with or without an issue.
func (s *Service) ListMissing(ctx context.Context) ([]MissingFile, error) {
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.queries.ListMissing(ctx, sqlc.ListMissingParams{ForeignLanguage: languages.Foreign, NativeLanguage: languages.Native})
	if err != nil {
		return nil, err
	}
	files := make([]MissingFile, 0, len(rows))
	for _, row := range rows {
		files = append(files, MissingFile{
			Kind: library.MediaKind(row.Kind), TMDBID: row.TmdbID, MediaFileID: row.MediaFileID,
			Title: row.Title, SeasonNumber: row.SeasonNumber, EpisodeNumber: row.EpisodeNumber, Languages: row.Languages,
		})
	}
	return files, nil
}
