package grabbing

import (
	"context"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// FileScores returns each file's custom format score against the title's current profile, as the
// upgrade check sees it. A file whose score cannot be fully evaluated is absent.
func (d *Domain) FileScores(ctx context.Context, title library.Title, kind library.MediaKind, files []*library.MediaFile) (map[int32]evaluation.Score, error) {
	scores := make(map[int32]evaluation.Score, len(files))
	if len(files) == 0 {
		return scores, nil
	}
	profile, err := evaluation.LoadProfile(ctx, d.pool, title.QualityProfileID)
	if err != nil {
		return nil, err
	}
	original, _, _ := strings.Cut(strings.ToLower(title.OriginalLanguage), "-")
	for _, file := range files {
		score := profile.Score(existingFile(file, kind, original).Facts, original)
		if score.Known {
			scores[file.ID] = score
		}
	}
	return scores, nil
}
