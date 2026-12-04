package series

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestParseSeasonFolder(t *testing.T) {
	for _, tc := range []struct {
		folder string
		season int
		ok     bool
	}{
		{"Saison 09", 9, true},
		{"Show (2020) Season 01", 1, true},
		{"Show S01-S03", 0, false},
	} {
		t.Run(tc.folder, func(t *testing.T) {
			season, ok := parseSeasonFolder(rx.NewSession(), tc.folder)
			if season != tc.season || ok != tc.ok {
				t.Fatalf("got (%d, %v), want (%d, %v)", season, ok, tc.season, tc.ok)
			}
		})
	}
}

func TestSimplifyTitle(t *testing.T) {
	const input = "[www.example.com] - Series.S03E14.720p.HDTV.X264-DIMENSION[rarbg]"
	const want = "Series.S03E14.720p.HDTV.X264-DIMENSION"
	if got := simplifyTitle(rx.NewSession(), input); got != want {
		t.Fatalf("simplify %q: got %q, want %q", input, got, want)
	}
}

func TestNormalizeTitle(t *testing.T) {
	const input = " The, Series: Title! "
	const want = "the series title"
	if got := normalizeTitle(rx.NewSession(), input); got != want {
		t.Fatalf("normalize %q: got %q, want %q", input, got, want)
	}
	const withoutLeadingSpace = "The, Series: Title!"
	if got := normalizeTitle(rx.NewSession(), withoutLeadingSpace); got != "series title" {
		t.Fatalf("normalize %q: got %q, want %q", withoutLeadingSpace, got, "series title")
	}
}
