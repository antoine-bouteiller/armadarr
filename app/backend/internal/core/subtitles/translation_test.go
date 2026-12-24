package subtitles

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func (suite *fixture) google(t *testing.T, respond func(*http.Request) int) {
	t.Helper()
	suite.translationSettings(t, settings.TranslationUpdate{GoogleTranslate: new(true)})
	suite.translationHTTP(func(req *http.Request) *http.Response {
		return translationReply(respond(req), `<div class="t0">Translated</div>`)
	})
}

func TestRunContinuesAfterStaleTranslationWithItsEngineSnapshot(t *testing.T) {
	suite := newFixture(t)
	var first library.SubtitleFile
	for id := int32(1); id <= 3; id++ {
		file := suite.movie(t, id)
		source := suite.sidecar(t, file, "fr", "", strings.ReplaceAll(text, "Hello", "[wind] Bonjour "+decimal(id)))
		if id == 1 {
			first = source
		}
	}
	var requests []string
	suite.google(t, func(req *http.Request) int {
		requests = append(requests, req.URL.Query().Get("q"))
		if len(requests) == 1 {
			if _, err := suite.translators.Update(t.Context(), translate.GoogleTranslate, translate.Change{Enabled: new(false)}); err != nil {
				t.Fatal(err)
			}
			writeFile(t, first.Path, strings.ReplaceAll(text, "Hello", "[rain] Bonjour 1"))
			stamp := time.Unix(0, first.Generation.MTimeNS)
			if err := os.Chtimes(first.Path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		return 200
	})
	suite.ageMissingWants(t)
	suite.runJob(t)
	if !slices.Equal(requests, []string{"Bonjour 1", "Bonjour 2", "Bonjour 3"}) {
		t.Fatalf("run requests: %v", requests)
	}
	suite.count(t, `history WHERE event='subtitle_translated'`, 2)
	suite.count(t, `issues`, 0)
	suite.runJob(t)
	suite.count(t, `issues`, 1)
	if len(requests) != 3 {
		t.Fatalf("disabled engines were used: %v", requests)
	}
}

func TestScheduledTranslationUsesPassedSourceOnceThenOpensIssue(t *testing.T) {
	suite := newFixture(t)
	ctx := t.Context()
	if err := suite.catalog.UpdateLanguages(ctx, library.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	file := suite.movie(t, 600)
	suite.sidecar(t, file, "fr", "", text)
	source := suite.sidecar(t, file, "de", "passed", strings.ReplaceAll(text, "Hello", "[music]")+"2\n00:00:02,000 --> 00:00:03,000\nHANS: Hallo\n\n")
	var lines []string
	suite.google(t, func(req *http.Request) int {
		params := req.URL.Query()
		lines = append(lines, params.Get("sl")+":"+params.Get("tl")+":"+params.Get("q"))
		return 200
	})
	suite.runJob(t)
	due := suite.addedAt(t, file).Add(72 * time.Hour)
	suite.now = func() time.Time { return due.Add(-time.Second) }
	suite.runJob(t)
	if len(lines) != 0 || len(suite.stored(t)) != 0 {
		t.Fatal("ran before due")
	}
	suite.now = func() time.Time { return due }
	suite.runJob(t)
	if !slices.Equal(lines, []string{"de:en:Hallo"}) || len(suite.stored(t)) != 0 {
		t.Fatalf("translation requests %v; issues %+v", lines, suite.stored(t))
	}
	var id int32
	var path, from, language string
	var mediaID int32
	err := suite.pool.QueryRow(ctx, `SELECT s.id,s.path,h.data::jsonb->>'source_path',h.data::jsonb->>'language',(h.data::jsonb->>'media_file_id')::int FROM subtitle_files s,history h WHERE s.origin='translated' AND s.verdict IS NULL AND s.provider IS NULL AND h.event='subtitle_translated'`).Scan(&id, &path, &from, &language, &mediaID)
	if err != nil || from != source.Path || language != "en" || mediaID != file.ID || filepath.Base(path) != "Film.en.srt" {
		t.Fatalf("translation history: %v %s %s %s %d", err, path, from, language, mediaID)
	}
	body, err := os.ReadFile(path) //nolint:gosec // Path comes from this test’s isolated catalog.
	if err != nil || string(body) != "1\n00:00:02,000 --> 00:00:03,000\nTranslated\n\n" {
		t.Fatalf("result: %q %v", body, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := suite.Delete(ctx, id, library.IdentifyFile(info)); err != nil {
		t.Fatal(err)
	}
	suite.count(t, `issues`, 0)
	if _, err := suite.Search(ctx, file.ID); err != nil {
		t.Fatal(err)
	}
	suite.count(t, `issues`, 0)
	suite.runJob(t)
	if issue := suite.missingIssue(t, file); len(lines) != 1 || issue.Params["language"] != "en" {
		t.Fatalf("repeated translation: %v, issue: %+v", lines, issue)
	}
}

func (suite *fixture) addedAt(t *testing.T, video library.MediaFile) time.Time {
	t.Helper()
	var added time.Time
	if err := suite.pool.QueryRow(t.Context(), `SELECT added_at FROM media_files WHERE id=$1`, video.ID).Scan(&added); err != nil {
		t.Fatal(err)
	}
	return added
}

func (suite *fixture) missingIssue(t *testing.T, video library.MediaFile) tasks.StoredIssue {
	t.Helper()
	var found []tasks.StoredIssue
	for _, issue := range suite.stored(t) {
		if issue.Source == searchSource && issue.Params["media_file_id"] == decimal(video.ID) && issue.Reason == "missing_subtitle" {
			found = append(found, issue)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	t.Fatalf("no missing subtitle issue for %s", video.Path)
	return tasks.StoredIssue{}
}

func (suite *fixture) missingIssueFor(t *testing.T, video library.MediaFile, language string) tasks.StoredIssue {
	t.Helper()
	subject := sidecarPath(video.Path, Want{Language: language})
	for _, issue := range suite.stored(t) {
		if issue.Source == searchSource && issue.Subject == subject && issue.Reason == "missing_subtitle" {
			return issue
		}
	}
	t.Fatalf("no missing %s subtitle issue for %s", language, video.Path)
	return tasks.StoredIssue{}
}
