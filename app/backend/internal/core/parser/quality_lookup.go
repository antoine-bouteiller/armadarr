package parser

import (
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/movie"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/series"
)

// QualityByName restores the quality-derived facts from a stored catalog name.
// An unrecognized name retains its identity but supplies no source, resolution or modifier.
func QualityByName(kind MediaKind, name string) Quality {
	switch kind {
	case MediaMovie:
		q := movie.QualityByName(name)
		return Quality{Name: name, Source: q.Source, Resolution: q.Resolution, Modifier: q.Modifier}
	case MediaSeries:
		q := series.QualityByName(name)
		return Quality{Name: name, Source: q.Source, Resolution: q.Resolution}
	default:
		return Quality{Name: name}
	}
}
