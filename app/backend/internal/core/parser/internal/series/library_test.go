package series

import (
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestLibraryEpisodeNames(t *testing.T) {
	for _, c := range []struct {
		input   string
		parse   func(*rx.Session, string) (Info, bool)
		episode int
		quality string
		source  int
	}{
		{"Show.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", ParseTitle, 1, "WEBDL-1080p", 3},
		{"Show (2020)/Season 01/E02.mkv", ParsePath, 2, "", 0},
	} {
		t.Run(c.input, func(t *testing.T) {
			info, ok := c.parse(rx.NewSession(), c.input)
			if !ok || info.SeasonNumber != 1 || !slices.Equal(info.EpisodeNumbers, []int{c.episode}) {
				t.Fatalf("got ok=%v, season %d, episodes %v; want S01E%02d", ok, info.SeasonNumber, info.EpisodeNumbers, c.episode)
			}
			if q := info.Quality.Quality; c.quality != "" && (q.Name != c.quality || q.Source != c.source) {
				t.Fatalf("quality = %+v; want %q, source %d", q, c.quality, c.source)
			}
		})
	}
}

func TestRejectsVersionDotNetCannotConvert(t *testing.T) {
	if _, ok := ParseTitle(rx.NewSession(), "Show.S01E01.1v\u0663.720p.HDTV-GRP.mkv"); ok {
		t.Fatal("parsed a version Sonarr's Convert.ToInt32 throws on")
	}
}
