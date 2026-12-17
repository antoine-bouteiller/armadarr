package subtitles

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func translatedPath(video library.MediaFile, language string) string {
	return strings.TrimSuffix(video.Path, filepath.Ext(video.Path)) + "." + language + ".srt"
}

func TestScheduledTranslationPublishesOnlyStrippedCuesWithOriginalTiming(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.sidecar(t, video, "fr", "", "1\n00:00:01,125 --> 00:00:02,345\nBonjour\n\n"+
		"2\n00:00:02,500 --> 00:00:02,750\n[music]\n\n"+
		"3\n00:00:03,002 --> 00:00:04,900\nAu revoir\nÀ demain\n\n"+
		"4\n00:00:05,100 --> 00:00:06,001\nMerci\n")
	suite.ageMissingWants(t)
	const key = "g-secret"
	suite.translationSettings(t, settings.TranslationUpdate{GeminiPriority: 1, GeminiModel: "fixture-model", GeminiAPIKey: new(key)})
	calls := 0
	suite.translationHTTP(func(req *http.Request) *http.Response {
		calls++
		expectGemini(t, req, "fixture-model", key, "Bonjour", "Au revoir\nÀ demain", "Merci")
		return geminiReply(t, "Good morning", "Goodbye\nSee you tomorrow", "Thank you")
	})
	suite.runJob(t)
	if calls != 1 {
		t.Fatalf("Gemini requests = %d; want 1", calls)
	}
	body, err := os.ReadFile(translatedPath(video, "en"))
	if err != nil {
		t.Fatal(err)
	}
	cues, err := transcoding.ParseSRT(body)
	want := []transcoding.Cue{
		{Number: 1, Start: 1125 * time.Millisecond, End: 2345 * time.Millisecond, Text: "Good morning"},
		{Number: 2, Start: 3002 * time.Millisecond, End: 4900 * time.Millisecond, Text: "Goodbye\nSee you tomorrow"},
		{Number: 3, Start: 5100 * time.Millisecond, End: 6001 * time.Millisecond, Text: "Thank you"},
	}
	if err != nil || !slices.Equal(cues, want) {
		t.Fatalf("published cues = %+v, %v; want %+v", cues, err, want)
	}
	suite.count(t, `subtitle_files WHERE origin='translated' AND verdict IS NULL AND provider IS NULL AND provider_subtitle_id IS NULL`, 1)
	suite.count(t, "issues", 0)
}

func (suite *fixture) namedSource(t *testing.T, video library.MediaFile, language, suffix, body string) int32 {
	t.Helper()
	source := suite.sidecar(t, video, language, "", body)
	path := strings.TrimSuffix(source.Path, ".srt") + suffix
	if err := os.Rename(source.Path, path); err != nil {
		t.Fatal(err)
	}
	suite.exec(t, `UPDATE subtitle_files SET path=$1 WHERE id=$2`, path, source.ID)
	return source.ID
}

func TestTranslationPrefersNativeThenShorterThenLexicalSources(t *testing.T) {
	suite := newFixture(t)
	if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	native := suite.movie(t, 1)
	suite.sidecar(t, native, "it", "", text)
	suite.namedSource(t, native, "fr", ".default.srt", strings.ReplaceAll(text, "Hello", "Native"))

	shorter := suite.movie(t, 2)
	suite.namedSource(t, shorter, "it", ".default.srt", text)
	suite.sidecar(t, shorter, "it", "", strings.ReplaceAll(text, "Hello", "Shorter"))

	lexical := suite.movie(t, 3)
	suite.namedSource(t, lexical, "it", ".hi.srt", text)
	suite.namedSource(t, lexical, "it", ".cc.srt", strings.ReplaceAll(text, "Hello", "Lexical"))

	suite.ageMissingWants(t)
	var requests []string
	suite.google(t, func(req *http.Request) int {
		query := req.URL.Query()
		requests = append(requests, query.Get("sl")+":"+query.Get("q"))
		return http.StatusOK
	})
	suite.runJob(t)
	slices.Sort(requests)
	if want := []string{"fr:Native", "it:Lexical", "it:Shorter"}; !slices.Equal(requests, want) {
		t.Fatalf("selected sources = %q; want %q", requests, want)
	}
	suite.count(t, "history WHERE event='subtitle_translated'", 3)
}

func TestDueTranslationAlertsWithOnlyIneligibleSources(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 1)
	suite.sidecar(t, video, "fr", "invalid", text)
	suite.sidecar(t, video, "it", "inconclusive", text)
	forcedID := suite.namedSource(t, video, "de", ".forced.srt", text)
	suite.exec(t, `UPDATE subtitle_files SET forced=true WHERE id=$1`, forcedID)
	suite.sidecar(t, video, "es", "passed", strings.ReplaceAll(text, "Hello", "[music]"))
	suite.sidecar(t, video, "pt", "passed", text+"2\n00:00:02,000 --> 00:00:03,000\n")
	missing := suite.sidecar(t, video, "nl", "passed", text)
	if err := os.Remove(missing.Path); err != nil {
		t.Fatal(err)
	}
	// Valid SubRip bytes alone do not make a different sidecar format eligible.
	suite.namedSource(t, video, "pl", ".ass", text)
	suite.exec(t, `UPDATE media_files SET media_info='{"tracks":[{"kind":"subtitle","language":"sv","codec":"subrip"}]}' WHERE id=$1`, video.ID)
	other := suite.movie(t, 2)
	suite.sidecar(t, other, "fr", "passed", text)
	suite.sidecar(t, other, "en", "", text) // This video's own want is already met.

	suite.ageMissingWants(t)
	before := suite.missingIssue(t, video)
	suite.google(t, func(*http.Request) int {
		t.Fatal("an ineligible source reached the translation engine")
		return http.StatusOK
	})
	suite.runJob(t)
	after := suite.missingIssue(t, video)
	if after.Params["alert"] != "true" || after.ID != before.ID || !after.FirstSeenAt.Equal(before.FirstSeenAt) {
		t.Fatalf("no-source alert changed issue identity: before %+v; after %+v", before, after)
	}
	suite.noTranslation(t, video, "en")
}

func (suite *fixture) noTranslation(t *testing.T, video library.MediaFile, target string) {
	t.Helper()
	if _, err := os.Stat(translatedPath(video, target)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected %s translation artifact: %v", target, err)
	}
	suite.count(t, "subtitle_files WHERE origin='translated'", 0)
	suite.count(t, "history WHERE event='subtitle_translated'", 0)
	suite.count(t, "file_publications", 0)
}
