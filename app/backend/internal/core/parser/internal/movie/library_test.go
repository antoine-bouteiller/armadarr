package movie

import (
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestParsesLibraryNames(t *testing.T) {
	for _, tc := range []struct {
		name, quality, edition, group string
		version, year, source         int
	}{
		{"Life of Pi (2012) {tmdb-87827} - [Bluray-1080p Proper][AC3 5.1][x265]-YAWNTiC.mkv", "Bluray-1080p", "", "YAWNTiC", 2, 2012, 9},
		{"Mr. Nobody (2009) {tmdb-31011} - {edition-Theatrical} [Bluray-1080p][DTS 5.1][x265]-LiNUX.mkv", "Bluray-1080p", "Theatrical", "LiNUX", 1, 2009, 9},
		{"Star Wars (1977) {tmdb-11} - [DSNP][WEBDL-1080p][EAC3 Atmos 5.1][h264]-PiRaTeS.mkv", "WEBDL-1080p", "", "PiRaTeS", 1, 1977, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := rx.NewSession()
			got, ok := Parse(s, tc.name)
			if !ok || len(s.TimedOut) != 0 || got.Quality.Quality.Name != tc.quality || got.Edition != tc.edition || got.ReleaseGroup != tc.group || got.Quality.Revision.Version != tc.version || got.Year != tc.year || got.Quality.Quality.Source != tc.source {
				t.Fatalf("Parse() = %+v, %t (timeouts: %v); want quality %q, edition %q, group %q, revision v%d, year %d, source %d", got, ok, s.TimedOut, tc.quality, tc.edition, tc.group, tc.version, tc.year, tc.source)
			}
		})
	}
}

func TestListsQualitiesInDefaultWeightOrder(t *testing.T) {
	want := []string{
		"Unknown", "WORKPRINT", "CAM", "TELESYNC", "TELECINE", "REGIONAL", "DVDSCR", "SDTV", "DVD", "DVD-R",
		"WEBDL-480p", "WEBRip-480p", "Bluray-480p", "Bluray-576p", "HDTV-720p", "WEBDL-720p", "WEBRip-720p", "Bluray-720p",
		"HDTV-1080p", "WEBDL-1080p", "WEBRip-1080p", "Bluray-1080p", "Remux-1080p",
		"HDTV-2160p", "WEBDL-2160p", "WEBRip-2160p", "Bluray-2160p", "Remux-2160p", "BR-DISK", "Raw-HD",
	}
	if got := Qualities(); !slices.Equal(got, want) {
		t.Fatalf("Qualities() = %q, want %q", got, want)
	}
}
