package parser

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/series"
)

func TestParsesLibraryMovieNames(t *testing.T) {
	tests := []struct {
		name string
		want Movie
	}{
		{
			"Life of Pi (2012) {tmdb-87827} - [Bluray-1080p Proper][AC3 5.1][x265]-YAWNTiC.mkv",
			Movie{Year: 2012, ReleaseGroup: "YAWNTiC", Quality: Quality{Name: "Bluray-1080p", Version: 2}},
		},
		{
			"Mr. Nobody (2009) {tmdb-31011} - {edition-Theatrical} [Bluray-1080p][DTS 5.1][x265]-LiNUX.mkv",
			Movie{Year: 2009, Edition: "Theatrical", ReleaseGroup: "LiNUX", Quality: Quality{Name: "Bluray-1080p", Version: 1}},
		},
		{
			"Star Wars (1977) {tmdb-11} - [DSNP][WEBDL-1080p][EAC3 Atmos 5.1][h264]-PiRaTeS.mkv",
			Movie{Year: 1977, ReleaseGroup: "PiRaTeS", Quality: Quality{Name: "WEBDL-1080p", Source: 7, Version: 1}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseMovie(tc.name)
			if !ok {
				t.Fatal("did not parse")
			}
			if got.Year != tc.want.Year || got.Edition != tc.want.Edition || got.ReleaseGroup != tc.want.ReleaseGroup ||
				got.Quality.Name != tc.want.Quality.Name || got.Quality.Version != tc.want.Quality.Version ||
				tc.want.Quality.Source != 0 && got.Quality.Source != tc.want.Quality.Source || len(got.TimedOut) > 0 {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMovieKeepsLegacyIDsWhenTerminalSubtitleResemblesGroup(t *testing.T) {
	got, ok := ParseMovie("Arrival.2016.1080p.BluRay.FRENCH.ENGLISH-SUBS")
	if !ok {
		t.Fatal("did not parse")
	}
	if !slices.Equal(got.Languages, []int{1, 2}) || !slices.Equal(got.AudioLanguages, []int{2}) {
		t.Fatalf("legacy languages = %v, audio languages = %v; want [1 2] and [2]", got.Languages, got.AudioLanguages)
	}
}

func TestMovieMultiSubtitleListDoesNotCountAsAudio(t *testing.T) {
	for _, tag := range []string{"MULTi-SUBS", "MULTi_sub", "MULTi.subtitle", "MULTisubtitles"} {
		t.Run(tag, func(t *testing.T) {
			got, ok := ParseMovie("Arrival.2016.FRENCH.[" + tag + ":English+Spanish].1080p.BluRay.x264-GRP")
			if !ok || got.MultiAudio || !slices.Equal(got.AudioLanguages, []int{2}) {
				t.Fatalf("got %+v, %v; want only French audio", got, ok)
			}
		})
	}
}

func TestEpisodeMultiSubtitleListDoesNotCountAsAudio(t *testing.T) {
	got, ok := ParseEpisode("Show.S01E01.FRENCH.[MULTi-SUBS:English+Spanish].1080p.BluRay.x264-GRP")
	if !ok || got.MultiAudio || !slices.Equal(got.AudioLanguages, []int{2}) {
		t.Fatalf("got %+v, %v; want only French audio", got, ok)
	}
}

func TestParsesLibraryEpisodeName(t *testing.T) {
	got, ok := ParseEpisode("Show.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv")
	if !ok || !slices.Equal(got.Seasons, []int{1}) || !slices.Equal(got.Episodes, []int{1}) ||
		got.Quality.Name != "WEBDL-1080p" || got.Quality.Source != 3 || got.SeriesTitle != "Show" {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestMultiSeasonPackListsEverySeason(t *testing.T) {
	got, ok := ParseEpisode("Show.S01-S03.1080p.BluRay.x264-GRP")
	if !ok || !got.FullSeason || got.ReleaseType != 4 || !slices.Equal(got.Seasons, []int{1, 2, 3}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestExplicitSeasonListDoesNotFillTheGap(t *testing.T) {
	got, ok := ParseEpisode("Show.S01+S03.1080p.BluRay.x264-GRP")
	if !ok || !got.FullSeason || !slices.Equal(got.Seasons, []int{1, 3}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestQualifiedSeasonListsAreNotFullPacks(t *testing.T) {
	for _, tc := range []struct {
		qualifier string
		extra     bool
	}{
		{"EXTRAS", true},
		{"[EXTRAS]", true},
		{"(SUBPACK)", true},
		{"Vol.1", false},
		{"(Vol.1)", false},
		{"[Part.2]", false},
	} {
		t.Run(tc.qualifier, func(t *testing.T) {
			got, ok := ParseEpisode("Show.S01+S03." + tc.qualifier + ".1080p.BluRay.x264-GRP")
			if !ok || !slices.Equal(got.Seasons, []int{1, 3}) || got.FullSeason ||
				got.IsSeasonExtra != tc.extra || got.IsPartialSeason == tc.extra {
				t.Fatalf("got %+v, %v; want seasons [1 3] with qualifier %q and no full season", got, ok, tc.qualifier)
			}
		})
	}
}

func TestParsesEpisodeFileInSeasonFolder(t *testing.T) {
	got, ok := ParseEpisodePath("Show (2020)/Season 01/E02.mkv")
	if !ok || !slices.Equal(got.Seasons, []int{1}) || !slices.Equal(got.Episodes, []int{2}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestUnparsableNameFails(t *testing.T) {
	if _, ok := ParseMovie("readme.txt"); ok {
		t.Error("movie parsed")
	}
	if _, ok := ParseEpisode("readme.txt"); ok {
		t.Error("episode parsed")
	}
}

func TestNameWithoutQualityParsesAsUnknown(t *testing.T) {
	m, ok := ParseMovie("Movie Title 2010")
	if !ok || m.Quality.Name != "Unknown" {
		t.Fatalf("movie got %+v, %v", m, ok)
	}
	e, ok := ParseEpisode("Show S01E01")
	if !ok || e.Quality.Name != "Unknown" {
		t.Fatalf("episode got %+v, %v", e, ok)
	}
}

func TestCleanTitleFollowsMediaKind(t *testing.T) {
	if got := CleanTitle(MediaMovie, "Über Café"); got != "uebercafe" {
		t.Errorf("movie = %q", got)
	}
	if got := CleanTitle(MediaSeries, "Über Café"); got != "ubercafe" {
		t.Errorf("series = %q", got)
	}
}

func TestQualitiesFollowMediaKind(t *testing.T) {
	movies, shows := Qualities(MediaMovie), Qualities(MediaSeries)
	if movies[0] != "Unknown" || shows[0] != "Unknown" {
		t.Fatalf("first quality: %q, %q", movies[0], shows[0])
	}
	if !slices.Contains(movies, "Remux-1080p") || slices.Contains(movies, "Bluray-1080p Remux") {
		t.Errorf("movie qualities: %q", movies)
	}
	if !slices.Contains(shows, "Bluray-1080p Remux") || slices.Contains(shows, "Remux-1080p") {
		t.Errorf("series qualities: %q", shows)
	}
}

// 22 "a" and a "b" stay under the 24 leading alphanumerics Sonarr rejects as a hashed release,
// while ^(a+)+$ still backtracks for about 100 ms on them.
const catastrophicName = "aaaaaaaaaaaaaaaaaaaaaab.S01E01.mkv"

func registerCatastrophic(t *testing.T, copies int) string {
	t.Helper()
	re := rx.MustCompile(`^(a+)+$`, 0)
	for range copies {
		t.Cleanup(series.PrependTitlePatternForTest(re))
	}
	return re.String()
}

func TestTimedOutPatternIsSkippedAndReported(t *testing.T) {
	pattern := registerCatastrophic(t, 1)
	start := time.Now()
	got, ok := ParseEpisode(catastrophicName)
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("parse took %v", d)
	}
	if !ok || !slices.Equal(got.Seasons, []int{1}) || !slices.Equal(got.Episodes, []int{1}) {
		t.Fatalf("got %+v, %v", got, ok)
	}
	if !slices.Equal(got.TimedOut, []string{pattern}) {
		t.Fatalf("TimedOut = %q", got.TimedOut)
	}
}

func TestBudgetBoundsPatternWithManyMatches(t *testing.T) {
	start := time.Now()
	got, _ := ParseEpisode(strings.Repeat("German.", 1000) + "S01E01.mkv")
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Errorf("parse took %v", d)
	}
	if !slices.Contains(got.TimedOut, rx.Budget) {
		t.Fatalf("TimedOut = %q", got.TimedOut)
	}
}

func TestParseStopsWhenBudgetIsSpent(t *testing.T) {
	registerCatastrophic(t, 40)
	start := time.Now()
	got, _ := ParseEpisode(catastrophicName)
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Errorf("parse took %v", d)
	}
	if !slices.Contains(got.TimedOut, rx.Budget) {
		t.Fatalf("TimedOut = %q", got.TimedOut)
	}
	if n := strings.Count(strings.Join(got.TimedOut, "\n"), "^(a+)+$"); n >= 40 {
		t.Fatalf("all %d copies ran", n)
	}
}
