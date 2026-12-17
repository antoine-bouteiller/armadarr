package subtitles

import (
	"bytes"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

func TestTranslationBudgetCountsFailedFailoverOnceAndRetriesDeferredWants(t *testing.T) {
	suite := newFixture(t)
	videos := make([]library.MediaFile, 5)
	for index := range videos {
		id := int32(index + 1)
		videos[index] = suite.movie(t, id)
		suite.sidecar(t, videos[index], "fr", "", strings.ReplaceAll(text, "Hello", "Bonjour "+decimal(id)))
	}
	suite.ageMissingWants(t)
	const key = "g-secret"
	suite.translationSettings(t, settings.TranslationUpdate{GeminiPriority: 1, GeminiModel: "fixture-model", GeminiAPIKey: new(key), GoogleWebPriority: 2})
	calls := 0
	firstRun := true
	suite.translationHTTP(func(req *http.Request) *http.Response {
		calls++
		switch calls {
		case 1:
			expectGemini(t, req, "fixture-model", key, "Bonjour 1")
			return translationReply(http.StatusTooManyRequests, "")
		case 2:
			expectGoogleWeb(t, req, "fr", "en", "Bonjour 1")
			return translationReply(http.StatusServiceUnavailable, "")
		case 3, 4:
			cue := []string{"Bonjour 2", "Bonjour 3"}[calls-3]
			expectGoogleWeb(t, req, "fr", "en", cue)
			return translationReply(http.StatusOK, `<div class="t0">Translated by Google</div>`)
		case 5, 6, 7:
			if firstRun {
				t.Fatal("first run exceeded the budget of three distinct wants")
			}
			cue := []string{"Bonjour 1", "Bonjour 4", "Bonjour 5"}[calls-5]
			expectGemini(t, req, "fixture-model", key, cue)
			return geminiReply(t, "Translated by Gemini")
		default:
			t.Fatalf("unexpected translation request %d", calls)
			return nil
		}
	})
	suite.runJob(t)
	if calls != 4 {
		t.Fatalf("first run made %d requests; want 4 across 3 wants", calls)
	}
	suite.count(t, `history WHERE event='subtitle_translated'`, 2)
	for _, video := range []library.MediaFile{videos[0], videos[3], videos[4]} {
		if issue := suite.missingIssue(t, video); issue.Params["alert"] != "false" {
			t.Fatalf("failed or deferred want was alerted: %+v", issue)
		}
	}
	if issues := suite.stored(t); len(issues) != 3 {
		t.Fatalf("issues after first run: %+v", issues)
	}

	firstRun = false
	suite.runJob(t)
	if calls != 7 {
		t.Fatalf("both runs made %d requests; want 7", calls)
	}
	suite.count(t, `history WHERE event='subtitle_translated'`, 5)
	suite.count(t, `issues`, 0)
}

func TestTranslationRollsBackPublicationAndCanRetry(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.sidecar(t, video, "fr", "", text)
	suite.ageMissingWants(t)
	before := suite.missingIssue(t, video)
	calls := 0
	suite.google(t, func(req *http.Request) int {
		calls++
		expectGoogleWeb(t, req, "fr", "en", "Hello")
		return http.StatusOK
	})
	suite.rejectCommit(t)
	suite.runJob(t)
	if calls != 1 {
		t.Fatalf("requests after failed commit = %d; want 1", calls)
	}
	suite.noTranslation(t, video, "en")
	if after := suite.missingIssue(t, video); after.ID != before.ID || after.Params["alert"] != "false" || !after.FirstSeenAt.Equal(before.FirstSeenAt) {
		t.Fatalf("failed commit changed the issue: %+v", after)
	}

	suite.exec(t, `ALTER TABLE history DROP CONSTRAINT reject_install`)
	suite.runJob(t)
	if calls != 2 {
		t.Fatalf("requests after retry = %d; want 2", calls)
	}
	suite.count(t, `subtitle_files WHERE origin='translated'`, 1)
	suite.count(t, `history WHERE event='subtitle_translated'`, 1)
	suite.count(t, `issues`, 0)
}

func TestTranslationAlertsOnlyWhenSettingsAreDisabledNotLimitedOrUnreadable(t *testing.T) {
	suite := newFixture(t)
	for title := int32(1); title <= 4; title++ {
		suite.sidecar(t, suite.movie(t, title), "fr", "", text)
	}
	suite.ageMissingWants(t)
	const key = "g-secret"
	suite.translationSettings(t, settings.TranslationUpdate{GeminiPriority: 1, GeminiModel: "fixture-model", GeminiAPIKey: new(key), GoogleWebPriority: 2})
	var requests []string
	suite.translationHTTP(func(req *http.Request) *http.Response {
		requests = append(requests, req.URL.Host)
		return translationReply(http.StatusTooManyRequests, "")
	})
	suite.runJob(t)
	want := []string{"generativelanguage.googleapis.com", "translate.google.com"}
	if !slices.Equal(requests, want) {
		t.Fatalf("limited engine requests = %v; want %v", requests, want)
	}
	suite.count(t, `issues WHERE params->>'alert'='false'`, 4)

	// The envelope prefix passes the database's shape check but cannot be opened.
	suite.exec(t, `UPDATE settings SET value=$1 WHERE key='subtitles.translation'`, "v1:invalid envelope "+key)
	var logs bytes.Buffer
	func() {
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		defer slog.SetDefault(previous)
		suite.runJob(t)
	}()
	if strings.Count(logs.String(), "subtitle translation settings unavailable") != 1 || strings.Contains(logs.String(), key) {
		t.Fatal("expected exactly one settings diagnostic without the secret")
	}
	suite.count(t, `issues WHERE params->>'alert'='false'`, 4)

	suite.exec(t, `DELETE FROM settings WHERE key='subtitles.translation'`)
	suite.runJob(t)
	suite.count(t, `issues WHERE params->>'alert'='true'`, 4)
	if !slices.Equal(requests, want) {
		t.Fatalf("unreadable or disabled configuration sent requests: %v", requests[len(want):])
	}
	suite.count(t, `history WHERE event='subtitle_translated'`, 0)
	suite.count(t, `subtitle_files WHERE origin='translated'`, 0)
}
