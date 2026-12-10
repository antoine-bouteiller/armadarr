package importing

import (
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestFileMatchUsesLinkedCatalogAndParsedName(t *testing.T) {
	catalog := fileMatchCatalog()
	for _, tc := range []struct {
		name, file    string
		movie, series int32
		assignment    *int32
		wantEpisode   int32
		wantReason    string
	}{
		{name: "movie with an unrecognized title", movie: 1, file: "Unlisted.Name.2020.mkv"},
		{name: "another movie", movie: 1, file: "Another.Film.2020.mkv", wantReason: "unmatched_file"},
		{name: "wrong year", movie: 1, file: "Linked.Film.2022.mkv", wantReason: "unmatched_file"},
		{name: "shared alias", movie: 1, file: "Shared.Film.2020.mkv", wantReason: "ambiguous"},
		{name: "known movie ambiguity excluding link", movie: 3, file: "Shared.Film.2020.mkv", wantReason: "unmatched_file"},
		{name: "unparseable movie", movie: 1, file: "a1b2c3.mkv", wantReason: "unmatched_file"},
		{name: "assigned movie", movie: 1, file: "a1b2c3.mkv", assignment: new(int32(0))},
		{name: "multi episode never assigned as movie", movie: 1, file: "Show.S01E05E06.mkv", assignment: new(int32(0)), wantReason: "multi_episode_file"},
		{name: "series alternate title", series: 10, file: "Different.Name.S01E04.mkv", wantEpisode: 104},
		{name: "another show's episode", series: 10, file: "Other.Show.S01E04.mkv", wantReason: "unmatched_file"},
		{name: "shared series alias", series: 10, file: "Shared.Show.S01E04.mkv", wantReason: "ambiguous"},
		{name: "known series ambiguity excluding link", series: 30, file: "Shared.Show.S01E04.mkv", wantReason: "unmatched_file"},
		{name: "unrecognized title", series: 10, file: "Scene.Name.S01E04.mkv", wantEpisode: 104},
		{name: "season folder provides parse", series: 10, file: "Season 1/04.mp4", wantEpisode: 104},
		{name: "unknown episode", series: 10, file: "Show.S01E30.mkv", wantReason: "unmatched_file"},
		{name: "whole pack is not an episode", series: 10, file: "Show.S01.1080p.mkv", wantReason: "unmatched_file"},
		{name: "multi episode never assigned", series: 10, file: "Show.S01E05E06.mkv", assignment: new(int32(104)), wantReason: "multi_episode_file"},
		{name: "assigned replaces another title", series: 10, file: "Other.Show.S01E99.mkv", assignment: new(int32(104)), wantEpisode: 104},
		{name: "assignment from another series", series: 10, file: "Show.S01E04.mkv", assignment: new(int32(204)), wantReason: "unmatched_file"},
		{name: "absolute number", series: 40, file: "[Fansub] Anime Show - 20 [1080p].mkv", wantEpisode: 420},
		{name: "absolute range", series: 40, file: "[Fansub] Anime Show - 20-21 [1080p].mkv", wantReason: "multi_episode_file"},
		{name: "unique air date", series: 30, file: "Daily.Show.2026.02.02.mkv", wantEpisode: 302},
		{name: "duplicate air date", series: 30, file: "Daily.Show.2026.02.03.mkv", wantReason: "unmatched_file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matcher, err := newFileMatcher(catalog, tc.movie, tc.series)
			if err != nil {
				t.Fatal(err)
			}
			match, reason := matcher.match(tc.file, tc.assignment)
			if reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q (parsed %+v)", reason, tc.wantReason, match.Parsed)
			}
			if reason != "" {
				if match.Movie != nil || match.Episode != nil {
					t.Fatalf("rejected file has a target: %+v", match)
				}
				return
			}
			if tc.movie != 0 {
				if match.Movie == nil || match.Movie.ID != tc.movie || match.Episode != nil {
					t.Fatalf("movie match = %+v, want only movie %d", match, tc.movie)
				}
			} else if match.Episode == nil || match.Episode.ID != tc.wantEpisode || match.Episode.SeriesID != tc.series || match.Movie != nil {
				t.Fatalf("episode match = %+v, want series %d episode %d", match, tc.series, tc.wantEpisode)
			}
		})
	}
}

func fileMatchCatalog() *grabbing.Catalog {
	movie := func(id int32, title string, alternate ...string) grabbing.CatalogMovie {
		return grabbing.CatalogMovie{Movie: library.Movie{Title: library.Title{ID: id, Title: title, Year: new(int32(2020))}}, AlternateTitles: alternate}
	}
	series := func(id int32, title, typ string, alternate []string, episodes ...library.Episode) grabbing.CatalogSeries {
		return grabbing.CatalogSeries{Series: library.Series{
			Title: library.Title{ID: id, Title: title}, SeriesType: library.SeriesType(typ),
			Seasons: []library.Season{{Number: 1, Episodes: episodes}},
		}, AlternateTitles: alternate}
	}
	feb2 := time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC)
	feb3 := feb2.Add(24 * time.Hour)
	return grabbing.NewCatalog([]grabbing.CatalogMovie{
		movie(1, "Linked Film", "Shared Film"), movie(2, "Another Film", "Shared Film"), movie(3, "Third Film"),
	}, []grabbing.CatalogSeries{
		series(10, "Show", "standard", []string{"Different Name", "Shared Show"},
			library.Episode{ID: 101, Number: 1}, library.Episode{ID: 102, Number: 2}, library.Episode{ID: 103, Number: 3},
			library.Episode{ID: 104, Number: 4}, library.Episode{ID: 105, Number: 5}, library.Episode{ID: 106, Number: 6}),
		series(20, "Other Show", "standard", []string{"Shared Show"}, library.Episode{ID: 204, Number: 4}),
		series(30, "Daily Show", "daily", nil, library.Episode{ID: 302, Number: 2, AiredAt: &feb2},
			library.Episode{ID: 303, Number: 3, AiredAt: &feb3}, library.Episode{ID: 304, Number: 4, AiredAt: &feb3}),
		series(40, "Anime Show", "anime", nil, library.Episode{ID: 420, Number: 1, AbsoluteNumber: new(int32(20))}),
	})
}
