package series

import (
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestLibraryEpisodeNames(t *testing.T) {
	for _, tc := range []struct {
		input   string
		parse   func(*rx.Session, string) (Info, bool)
		episode int
		quality string
		source  int
	}{
		{"Show.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", ParseTitle, 1, "WEBDL-1080p", 3},
		{"Show (2020)/Season 01/E02.mkv", ParsePath, 2, "", 0},
	} {
		t.Run(tc.input, func(t *testing.T) {
			info, ok := tc.parse(rx.NewSession(), tc.input)
			if !ok || info.SeasonNumber != 1 || !slices.Equal(info.EpisodeNumbers, []int{tc.episode}) {
				t.Fatalf("got ok=%v, season %d, episodes %v; want S01E%02d", ok, info.SeasonNumber, info.EpisodeNumbers, tc.episode)
			}
			if q := info.Quality.Quality; tc.quality != "" && (q.Name != tc.quality || q.Source != tc.source) {
				t.Fatalf("quality = %+v; want %q, source %d", q, tc.quality, tc.source)
			}
		})
	}
}

func TestRejectsVersionDotNetCannotConvert(t *testing.T) {
	if _, ok := ParseTitle(rx.NewSession(), "Show.S01E01.1v\u0663.720p.HDTV-GRP.mkv"); ok {
		t.Fatal("parsed a version Sonarr's Convert.ToInt32 throws on")
	}
}
