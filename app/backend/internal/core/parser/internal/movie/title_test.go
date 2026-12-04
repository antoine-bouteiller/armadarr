package movie

import (
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestNormalizesTitle(t *testing.T) {
	for _, tc := range []fixtureValue[string]{
		{"The  Good:  Movie & You", "good movie you"},
		{"L’été / Movie_One", "lété movie_one"},
		{"  The M.I.X.  ", "the mix"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if got := normalizeTitle(rx.NewSession(), tc.input); got != tc.want {
				t.Fatalf("normalized title = %q, want %q", got, tc.want)
			}
		})
	}
}
