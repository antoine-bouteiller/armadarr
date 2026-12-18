package subtitles

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
)

func TestUnavailableIntegrationsNeverAuthorizeFallback(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 601)
	suite.sidecar(t, file, "fr", "", text)
	suite.runJob(t)
	issue := suite.stored(t)[0]
	suite.now = func() time.Time { return issue.FirstSeenAt.Add(72 * time.Hour) }
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	attempted := false
	http.DefaultTransport = transport(func(*http.Request) (*http.Response, error) {
		attempted = true
		return nil, errors.New("unexpected request")
	})
	if _, err := suite.settings.Update(t.Context(), settings.TranslationUpdate{GoogleWebPriority: 1}); err != nil {
		t.Fatal(err)
	}
	suite.runJob(t)
	if attempted {
		t.Error("an unavailable translation client sent subtitle text")
	}
	suite.count(t, `issues WHERE params->>'alert'='false'`, 1)
	if _, err := suite.settings.Update(t.Context(), settings.TranslationUpdate{}); err != nil {
		t.Fatal(err)
	}
	account, err := suite.providers.Create(t.Context(), providers.OpenSubtitlesCom, providers.Change{Name: new("Pending"), Priority: new(int32(1)), Enabled: new(true)})
	if err != nil {
		t.Fatal(err)
	}
	suite.runJob(t)
	suite.count(t, `issues WHERE params->>'alert'='false'`, 1)
	if _, err := suite.Search(t.Context(), file.ID); !errors.Is(err, providers.ErrUnavailable) {
		t.Fatalf("eligible search: got %v, want unavailable", err)
	}
	if err := suite.providers.Delete(t.Context(), account.ID); err != nil {
		t.Fatal(err)
	}
	suite.runJob(t)
	suite.count(t, `issues WHERE params->>'alert'='true'`, 1)
	suite.count(t, `history`, 0)
}

func TestIneligibleProviderDoesNotBlockDueAlert(t *testing.T) {
	for _, tc := range []struct {
		name, language, imdb string
		year                 int
	}{
		{name: "unsupported language", language: "fr", year: 1984},
		{name: "TMDB without a year", language: "en"},
		{name: "unusable IMDb cannot replace a year", language: "en", imdb: "tt000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suite := newFixture(t)
			if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: tc.language, Foreign: tc.language}); err != nil {
				t.Fatal(err)
			}
			file := suite.movie(t, 601)
			suite.exec(t, `UPDATE movies SET year=NULLIF($1,0), imdb_id=NULLIF($2,'') WHERE tmdb_id=601`, tc.year, tc.imdb)
			suite.runJob(t)
			issues := suite.stored(t)
			if len(issues) != 1 || issues[0].Params["language"] != tc.language || issues[0].Params["alert"] != "false" {
				t.Fatalf("initial missing subtitle: %+v", issues)
			}
			first := issues[0]
			suite.now = func() time.Time { return first.FirstSeenAt.Add(72 * time.Hour) }

			if _, err := suite.providers.Create(t.Context(), providers.OpenSubtitlesCom, providers.Change{Name: new("Pending"), Priority: new(int32(1)), Enabled: new(true)}); err != nil {
				t.Fatal(err)
			}
			suite.runJob(t)
			issues = suite.stored(t)
			if len(issues) != 1 || issues[0].ID != first.ID || issues[0].Subject != sidecarPath(file.Path, Want{Language: tc.language}) || issues[0].Params["alert"] != "true" {
				t.Fatalf("due alert: %+v", issues)
			}
		})
	}
}
