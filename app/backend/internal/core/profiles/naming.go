package profiles

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// Naming holds the selected templates. An empty field means the guide no longer offers that key.
type Naming struct{ Movie, Season, Standard, Daily, Anime string }

// Naming reads the selected templates from the current guide, or returns ErrGuideUnavailable
// without an index. Callers must check that the template for the slot they need is non-empty.
func (s *Store) Naming(ctx context.Context) (Naming, error) {
	var naming Naming
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		index, err := readGuide(ctx, s.queries.WithTx(tx))
		if err != nil {
			return err
		}
		sel, err := selectionKey.Get(ctx, s.settings.WithTx(tx))
		if err != nil {
			return err
		}
		sel = sel.withNamingDefaults()
		movie, series := index.Movie.Naming, index.Series.Naming
		picked := sel.Series.MediaNaming
		naming = Naming{
			Movie:    movie["movie"][sel.Movie.MediaNaming.Movie],
			Season:   series["season"][picked.Season],
			Standard: series["episodes.standard"][picked.Episodes.Standard],
			Daily:    series["episodes.daily"][picked.Episodes.Daily],
			Anime:    series["episodes.anime"][picked.Episodes.Anime],
		}
		return nil
	})
	return naming, err
}

// SelectedMediaNaming stores guide keys, never templates.
type SelectedMediaNaming struct {
	Movie    string                `json:"movie,omitempty"`
	Season   string                `json:"season,omitempty"`
	Episodes SelectedEpisodeNaming `json:"episodes,omitzero"`
}

// SelectedEpisodeNaming selects one guide key per series type.
type SelectedEpisodeNaming struct {
	Standard string `json:"standard,omitempty"`
	Daily    string `json:"daily,omitempty"`
	Anime    string `json:"anime,omitempty"`
}

func (sel Selection) withNamingDefaults() Selection {
	sel.Movie.MediaNaming = sel.Movie.MediaNaming.withDefaults(parser.MediaMovie)
	sel.Series.MediaNaming = sel.Series.MediaNaming.withDefaults(parser.MediaSeries)
	return sel
}

func (n SelectedMediaNaming) withDefaults(kind parser.MediaKind) SelectedMediaNaming {
	if kind == parser.MediaMovie {
		n.Movie = fallbackKey(n.Movie, "standard")
	} else {
		n.Season = fallbackKey(n.Season, "default")
		n.Episodes.Standard = fallbackKey(n.Episodes.Standard, "default")
		n.Episodes.Daily = fallbackKey(n.Episodes.Daily, "default")
		n.Episodes.Anime = fallbackKey(n.Episodes.Anime, "default")
	}
	return n
}

func fallbackKey(key, defaultKey string) string {
	if key == "" {
		return defaultKey
	}
	return key
}

type namingChoice struct{ slot, key string }

func (n SelectedMediaNaming) choices(kind parser.MediaKind) []namingChoice {
	if kind == parser.MediaMovie {
		return []namingChoice{{"movie", n.Movie}}
	}
	return []namingChoice{
		{"season", n.Season},
		{"episodes.standard", n.Episodes.Standard},
		{"episodes.daily", n.Episodes.Daily},
		{"episodes.anime", n.Episodes.Anime},
	}
}

func validateNaming(kind parser.MediaKind, index KindIndex, sel KindSelection) *InvalidSelection {
	naming := sel.MediaNaming.withDefaults(kind)
	other := parser.MediaMovie
	if kind == parser.MediaMovie {
		other = parser.MediaSeries
	}
	for _, choice := range naming.choices(other) {
		if choice.key != "" {
			return &InvalidSelection{kind, choice.slot, "naming slot does not apply to this media kind"}
		}
	}
	for _, choice := range naming.choices(kind) {
		if index.Naming[choice.slot][choice.key] == "" {
			return &InvalidSelection{kind, choice.slot, fmt.Sprintf("unknown naming key %q", choice.key)}
		}
	}
	return nil
}
