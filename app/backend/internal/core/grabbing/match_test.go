package grabbing

import (
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestMatchesMovieByCatalogTitleAndYear(t *testing.T) {
	oldYear, year := int32(1933), int32(2005)
	catalog := NewCatalog([]CatalogMovie{
		{Movie: library.Movie{Title: library.Title{ID: 10, Title: "King Kong", Year: &oldYear}}},
		{Movie: library.Movie{Title: library.Title{ID: 20, Title: "King Kong", Year: &year}}, AlternateTitles: []string{"Le Roi Kong", "King Kong!"}},
	}, nil)
	for _, tc := range []struct {
		name     string
		release  string
		status   MatchStatus
		movieID  int32
		wantYear int
	}{
		{"year distinguishes remakes", "King.Kong.2005.1080p.BluRay.x264-GRP", MatchUnique, 20, 2005},
		{"alternate French title", "Le.Roi.Kong.2005.1080p.BluRay.x264-GRP", MatchUnique, 20, 2005},
		{"known wrong year", "King.Kong.2023.1080p.BluRay.x264-GRP", MatchNoTitle, 0, 2023},
		{"no year cannot choose a remake", "King.Kong.German.1080p.BluRay.x264-GRP", MatchAmbiguous, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := catalog.Match(tc.release, library.MediaMovie)
			if got.Status != tc.status || got.Parsed.Movie == nil || got.Parsed.Movie.Year != tc.wantYear {
				t.Fatalf("match = %+v, want %s with parsed year %d", got, tc.status, tc.wantYear)
			}
			if tc.movieID == 0 && got.Movie != nil || tc.movieID != 0 && (got.Movie == nil || got.Movie.ID != tc.movieID) {
				t.Fatalf("movie = %+v, want ID %d (0 is no movie)", got.Movie, tc.movieID)
			}
		})
	}
}

func TestMatchesOnlyCompleteNamedEpisodeCoverage(t *testing.T) {
	dailyAirDate := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)
	absolute := int32(33)
	catalog := NewCatalog(nil, []CatalogSeries{
		{
			Series: library.Series{Title: library.Title{ID: 10, Title: "Show"}, SeriesType: library.SeriesStandard, Seasons: []library.Season{
				{Number: 1, Selected: true, Episodes: []library.Episode{{ID: 12, Number: 2}, {ID: 13, Number: 3}}},
				{Number: 2, Selected: true, Episodes: []library.Episode{{ID: 21, Number: 1}}},
				{Number: 3, Selected: false, Episodes: []library.Episode{{ID: 31, Number: 1}}},
				{Number: 4, Selected: true},
			}},
			AlternateTitles: []string{"Another Show"},
		},
		{Series: library.Series{Title: library.Title{ID: 40, Title: "Some Anime Show"}, SeriesType: library.SeriesAnime, Seasons: []library.Season{
			{Number: 2, Episodes: []library.Episode{{ID: 41, Number: 1, AbsoluteNumber: &absolute}}},
		}}},
		{Series: library.Series{Title: library.Title{ID: 50, Title: "Late Talk"}, SeriesType: library.SeriesDaily, Seasons: []library.Season{
			{Number: 2026, Episodes: []library.Episode{{ID: 51, Number: 1, AiredAt: &dailyAirDate}}},
		}}},
	})
	for _, tc := range []struct {
		name, release string
		status        MatchStatus
		seriesID      int32
		ids           []int32
	}{
		{"named episodes", "Show.S01E02E03", MatchUnique, 10, []int32{12, 13}},
		{"missing named episode", "Show.S01E02E04", MatchIncomplete, 10, nil},
		{"nonadjacent full seasons include unselected", "Show.S01+S03.1080p.BluRay.x264-GRP", MatchUnique, 10, []int32{12, 13, 31}},
		{"missing season has no coverage", "Show.S01+S05.1080p.BluRay.x264-GRP", MatchIncomplete, 10, nil},
		{"empty season has no coverage", "Show.S01+S04.1080p.BluRay.x264-GRP", MatchIncomplete, 10, nil},
		{"part stays incomplete", "Show.S03.Part.1.1080p.WEBRip-GRP", MatchIncomplete, 10, nil},
		{"extras stay incomplete", "Show.S03.Extras.01.Deleted.Scenes.720p", MatchIncomplete, 10, nil},
		{"series alternate title", "Another.Show.S02E01", MatchUnique, 10, []int32{21}},
		{"anime absolute", "[HorribleSubs] Some Anime Show - 33 [720p]", MatchUnique, 40, []int32{41}},
		{"anime partial absolute coverage", "[HorribleSubs] Some Anime Show - 33~34 [720p]", MatchIncomplete, 40, nil},
		{"daily air date", "Late.Talk.2026.01.05.1080p.HDTV", MatchUnique, 50, []int32{51}},
		{"other series", "Different.Show.S01E02", MatchNoTitle, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := catalog.Match(tc.release, library.MediaSeries)
			if got.Status != tc.status || got.Parsed.Episode == nil {
				t.Fatalf("match = %+v, want %s with parsed facts", got, tc.status)
			}
			if tc.seriesID == 0 && got.Series != nil || tc.seriesID != 0 && (got.Series == nil || got.Series.ID != tc.seriesID) {
				t.Fatalf("series = %+v, want ID %d (0 is no series)", got.Series, tc.seriesID)
			}
			var ids []int32
			for _, episode := range got.Episodes {
				ids = append(ids, episode.ID)
				if episode.SeriesID != tc.seriesID || episode.ID == 31 && (episode.SeasonNumber != 3 || episode.Selected) {
					t.Fatalf("incorrect episode attribution: %+v", episode)
				}
			}
			if !slices.Equal(ids, tc.ids) {
				t.Fatalf("episode IDs = %v, want %v", ids, tc.ids)
			}
		})
	}
}

func TestSharedCategoryRequiresUniqueTitleAcrossKinds(t *testing.T) {
	// A real parser overlap: the movie is named after the series' episode designation.
	name := "Show.S01E02E03.German.1080p.BluRay.x264-GRP"
	movies := []CatalogMovie{{Movie: library.Movie{Title: library.Title{ID: 10, Title: "Show S01E02E03"}}}}
	for _, tc := range []struct {
		name   string
		series []CatalogSeries
		status MatchStatus
	}{
		{"only movie matches", nil, MatchUnique},
		{"incomplete series still competes", []CatalogSeries{{Series: library.Series{Title: library.Title{ID: 10, Title: "Show"}}}}, MatchAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog := NewCatalog(movies, tc.series)
			if got := catalog.Match(name, library.MediaMovie); got.Status != MatchUnique {
				t.Fatalf("movie-only match = %+v", got)
			}
			got := catalog.MatchKinds(name, library.MediaSeries, library.MediaMovie, library.MediaMovie)
			if got.Status != tc.status || got.Series != nil || len(got.Episodes) != 0 || (got.Movie != nil) != (tc.status == MatchUnique) {
				t.Fatalf("cross-kind match = %+v, want %s", got, tc.status)
			}
		})
	}
}

func TestReleaseLanguagesUseCatalogOriginalAndAudioTags(t *testing.T) {
	for _, tc := range []struct {
		name, release, original string
		kind                    library.MediaKind
		want                    []string
	}{
		{"untagged defaults to original", "Le.Roi.Kong.2005.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"en"}},
		{"French dub", "King.Kong.2005.FRENCH.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"fr"}},
		{"MULTi includes the original alongside dub", "King.Kong.2005.MULTi.FRENCH.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"en", "fr"}},
		{"multi subtitles are not audio", "King.Kong.2005.FRENCH.MULTi-Subs.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"fr"}},
		{"standalone multi audio with named subtitles", "Arrival.2016.FRENCH.MULTi.ENGLISH-SUBS.1080p.BluRay.x264-GRP", "ja", library.MediaMovie, []string{"fr", "ja"}},
		{"bracketed subtitle list and two audio tags", "Arrival.2016.FRENCH+GERMAN.[English/Spanish Subtitles].1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"de", "fr"}},
		{"underscore and attached subtitle qualifier", "Arrival.2016.FRENCH_EnglishSubs.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"fr"}},
		{"only subtitle tags default to original audio", "Arrival.2016.[English-Subs].1080p.BluRay.x264-GRP", "ja", library.MediaMovie, []string{"ja"}},
		{"multi inside a title is not audio", "Multi.World.2005.FRENCH.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"fr"}},
		{"series multi audio", "Show.S01E01.FRENCH.[MULTi].1080p.BluRay.x264-GRP", "ja", library.MediaSeries, []string{"fr", "ja"}},
		{"series subtitles not audio", "Show.S01E01.FRENCH.Multi.Subs.1080p.BluRay.x264-GRP", "ja", library.MediaSeries, []string{"fr"}},
		{"bracketed multi can be part of a subtitle tag", "Severance.S01E01.FRENCH.[MULTi]-Subs.1080p.BluRay.x264-GRP", "en", library.MediaSeries, []string{"fr"}},
		{"prefix subtitle list and repeated subtitle tags", "Severance.S01E01.FRENCH.Subs:English+Spanish.GERMAN-SUBS.1080p.BluRay.x264-GRP", "en", library.MediaSeries, []string{"fr"}},
		{"same language can appear in audio and subtitles", "Severance.S01E01.FRENCH.ENGLISH.[English-SUBS].[Spanish.Subs].1080p.BluRay.x264-GRP", "ja", library.MediaSeries, []string{"en", "fr"}},
		{"dotted subtitle suffix does not consume the dub", "Severance.S01E01.FRENCH.GERMAN.Subs.1080p.BluRay.x264-GRP", "en", library.MediaSeries, []string{"fr"}},
		{"subtitle prefix between language tags", "Movie.2016.1080p.BluRay.ENG.Sub.ITA.x264-GRP", "it", library.MediaMovie, []string{"en"}},
		{"Italian audio independent of Italian subtitles", "Movie.2016.1080p.BluRay.ITA.ENG.Sub.ITA.x264-GRP", "it", library.MediaMovie, []string{"en", "it"}},
		{"multi subtitles before French audio", "Movie.2016.1080p.BluRay.MULTi.Subs.FRENCH.x264-GRP", "en", library.MediaMovie, []string{"fr"}},
		{"explicit original", "Show.S01E01.ARABIC.Original.1080p.BluRay.x264-GRP", "en", library.MediaSeries, []string{"ar", "en"}},
		{"movie language ID 26 is Hindi", "King.Kong.2005.HINDI.1080p.BluRay.x264-GRP", "en", library.MediaMovie, []string{"hi"}},
		{"regional variants collapse to base code", "Show.S01E01.Portuguese.Brazilian.1080p.WEB-DL-GRP", "en", library.MediaSeries, []string{"pt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed := ParseRelease(tc.release, tc.kind)
			if got := parsed.Languages(tc.original); !slices.Equal(got, tc.want) {
				t.Fatalf("languages = %v, want %v", got, tc.want)
			}
		})
	}
}
