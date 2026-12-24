package subtitles

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
)

func (suite *fixture) translationSettings(t *testing.T, update settings.TranslationUpdate) {
	t.Helper()
	if _, err := suite.translationStore.Update(t.Context(), update); err != nil {
		t.Fatal(err)
	}
}

// useTranslators replaces the translation domain, which also forgets its backoff like a restart.
func (suite *fixture) useTranslators(client *http.Client) {
	suite.translationClient = client
	suite.translators = translate.NewProviders(suite.pool, suite.translationStore, client)
}

func (suite *fixture) translationHTTP(reply func(*http.Request) *http.Response) {
	suite.useTranslators(&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Body != nil {
			defer req.Body.Close()
		}
		return reply(req), nil
	})})
}

func translationReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func geminiReply(t *testing.T, cues ...string) *http.Response {
	t.Helper()
	replies := make([]map[string]any, len(cues))
	for i, cue := range cues {
		replies[i] = map[string]any{"index": i, "text": cue}
	}
	body, err := json.Marshal(replies)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(string(body))
	if err != nil {
		t.Fatal(err)
	}
	return translationReply(http.StatusOK, `{"candidates":[{"content":{"parts":[{"text":`+string(encoded)+`}]},"finishReason":"STOP"}]}`)
}

func expectGemini(t *testing.T, req *http.Request, model, key string, want ...string) {
	t.Helper()
	if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "generativelanguage.googleapis.com" ||
		req.URL.Path != "/v1beta/models/"+model+":generateContent" || req.URL.RawQuery != "" {
		t.Fatalf("expected Gemini model %q; got %s %s %s", model, req.Method, req.URL.Host, req.URL.Path)
	}
	if req.Header.Get("x-goog-api-key") != key {
		t.Fatal("Gemini did not receive the saved key")
	}
	var payload struct {
		Contents []struct {
			Parts []struct{ Text string }
		}
	}
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || len(payload.Contents) != 1 || len(payload.Contents[0].Parts) != 1 {
		t.Fatalf("invalid Gemini request payload: %v", err)
	}
	var sent []struct{ Text string }
	if err := json.Unmarshal([]byte(payload.Contents[0].Parts[0].Text), &sent); err != nil {
		t.Fatal(err)
	}
	cues := make([]string, len(sent))
	for i, cue := range sent {
		cues[i] = cue.Text
	}
	if !slices.Equal(cues, want) {
		t.Fatalf("Gemini cues = %q; want %q", cues, want)
	}
}

func expectGoogleWeb(t *testing.T, req *http.Request, source, target, cue string) {
	t.Helper()
	if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "translate.google.com" || req.URL.Path != "/m" {
		t.Fatalf("expected Google web; got %s %s %s", req.Method, req.URL.Host, req.URL.Path)
	}
	query := req.URL.Query()
	if len(query) != 3 || query.Get("sl") != source || query.Get("tl") != target || query.Get("q") != cue || req.Header.Get("x-goog-api-key") != "" {
		t.Fatal("Google web did not receive only the expected language pair and cue")
	}
}

func (suite *fixture) ageMissingWants(t *testing.T) {
	t.Helper()
	suite.runJob(t)
	suite.exec(t, `UPDATE media_files SET added_at=now()-interval '73 hours'`)
}

func TestTranslationUsesSavedProvidersFromNextRun(t *testing.T) {
	suite := newFixture(t)
	for title, cue := range []string{"Un", "Deux"} {
		suite.sidecar(t, suite.movie(t, int32(title+1)), "fr", "", strings.ReplaceAll(text, "Hello", cue))
	}
	suite.ageMissingWants(t)
	const key = "g-secret"
	suite.translationSettings(t, settings.TranslationUpdate{GeminiEnabled: new(true), GeminiModel: new("first-model"), GeminiAPIKey: new(key)})
	calls := 0
	suite.translationHTTP(func(req *http.Request) *http.Response {
		calls++
		switch calls {
		case 1:
			expectGemini(t, req, "first-model", key, "Un")
			// Save while the first request is in flight, omitting the write-only key.
			if _, err := suite.translators.Update(t.Context(), translate.Gemini, translate.Change{Model: new("next-model")}); err != nil {
				t.Fatal(err)
			}
			if _, err := suite.translators.Update(t.Context(), translate.GoogleTranslate, translate.Change{Enabled: new(true)}); err != nil {
				t.Fatal(err)
			}
			return geminiReply(t, "One")
		case 2:
			expectGemini(t, req, "first-model", key, "Deux")
			return geminiReply(t, "Two")
		case 3:
			expectGemini(t, req, "next-model", key, "Trois")
			return translationReply(http.StatusTooManyRequests, "")
		case 4:
			expectGoogleWeb(t, req, "fr", "en", "Trois")
			return translationReply(http.StatusOK, `<div class="t0">Three</div>`)
		case 5:
			expectGoogleWeb(t, req, "fr", "en", "Quatre")
			return translationReply(http.StatusOK, `<div class="t0">Four</div>`)
		default:
			t.Fatalf("unexpected translation request %d", calls)
			return nil
		}
	})
	next := func(title int32, cue string, wantCalls int) {
		t.Helper()
		suite.sidecar(t, suite.movie(t, title), "fr", "", strings.ReplaceAll(text, "Hello", cue))
		suite.ageMissingWants(t)
		suite.runJob(t)
		if calls != wantCalls {
			t.Fatalf("translation requests = %d; want %d", calls, wantCalls)
		}
	}
	suite.runJob(t)
	if calls != 2 {
		t.Fatalf("first run made %d requests; want 2", calls)
	}
	suite.count(t, "history WHERE event='subtitle_translated'", 2)

	next(3, "Trois", 4)
	if _, err := suite.translators.Update(t.Context(), translate.Gemini, translate.Change{Enabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	next(4, "Quatre", 5)
	suite.count(t, "history WHERE event='subtitle_translated'", 4)
	suite.count(t, "issues", 0)
	suite.count(t, "translation_provider_calls WHERE kind='translation'", 5)
}
