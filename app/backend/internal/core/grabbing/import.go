package grabbing

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// AssessImport returns whether the release may replace the current file and which formats name the import.
func AssessImport(ctx context.Context, pool *pgxpool.Pool, title library.Title, release ParsedRelease, name string, size int64, current *library.MediaFile) (bool, []string, error) {
	profile, err := evaluation.LoadProfile(ctx, pool, title.QualityProfileID)
	if err != nil {
		return false, nil, err
	}
	original, _, _ := strings.Cut(strings.ToLower(title.OriginalLanguage), "-")
	input := evaluation.Input{OriginalLanguage: original, Facts: parsedFacts(release, name, size, original)}
	file := existingFile(current, release.Kind, original)
	if release.Kind == library.MediaSeries {
		input.Episodes = []evaluation.Episode{{File: file}}
	} else {
		input.File = file
	}
	verdict := profile.Evaluate(input)
	var formats []string
	for _, format := range verdict.Score.MatchedFormats {
		if format.IncludeInRename {
			formats = append(formats, format.Name)
		}
	}
	canReplace := !slices.ContainsFunc(verdict.Reasons, func(reason evaluation.Reason) bool { return reason.Code == evaluation.ReasonNotUpgrade })
	return canReplace, formats, nil
}
