package subtitles

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
)

func (suite *fixture) translationSettings(t *testing.T, update settings.TranslationUpdate) {
	t.Helper()
	if _, err := suite.settings.Update(t.Context(), update); err != nil {
		t.Fatal(err)
	}
}

func (suite *fixture) translationHTTP(reply func(*http.Request) *http.Response) {
	suite.client = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Body != nil {
			defer req.Body.Close()
		}
		return reply(req), nil
	})}
}

func translationReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func geminiReply(t *testing.T, cues ...string) *http.Response {
	t.Helper()
	body, err := json.Marshal(cues)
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
	var cues []string
	if err := json.Unmarshal([]byte(payload.Contents[0].Parts[0].Text), &cues); err != nil || !slices.Equal(cues, want) {
		t.Fatalf("Gemini cues = %q, %v; want %q", cues, err, want)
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
	suite.exec(t, `UPDATE issues SET first_seen_at=now()-interval '73 hours' WHERE source='subtitles.search'`)
}

func TestTranslationUsesSavedEngineOrderAndModelFromNextRun(t *testing.T) {
	suite := newFixture(t)
	for title, cue := range []string{"Un", "Deux"} {
		suite.sidecar(t, suite.movie(t, int32(title+1)), "fr", "", strings.ReplaceAll(text, "Hello", cue))
	}
	suite.ageMissingWants(t)
	const key = "g-secret"
	suite.translationSettings(t, settings.TranslationUpdate{GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "first-model", GeminiAPIKey: new(key)})
	calls := 0
	suite.translationHTTP(func(req *http.Request) *http.Response {
		calls++
		switch calls {
		case 1:
			expectGemini(t, req, "first-model", key, "Un")
			// Save while the first request is in flight, omitting the write-only key.
			suite.translationSettings(t, settings.TranslationUpdate{GoogleWebPriority: 1, GeminiPriority: 2, GeminiModel: "next-model"})
			return geminiReply(t, "One")
		case 2:
			expectGemini(t, req, "first-model", key, "Deux")
			return geminiReply(t, "Two")
		case 3:
			expectGoogleWeb(t, req, "fr", "en", "Trois")
			return translationReply(http.StatusTooManyRequests, "")
		case 4:
			expectGemini(t, req, "next-model", key, "Trois")
			return geminiReply(t, "Three")
		default:
			t.Fatalf("unexpected translation request %d", calls)
			return nil
		}
	})
	suite.runJob(t)
	if calls != 2 {
		t.Fatalf("first run made %d requests; want 2", calls)
	}
	suite.count(t, "history WHERE event='subtitle_translated'", 2)

	suite.sidecar(t, suite.movie(t, 3), "fr", "", strings.ReplaceAll(text, "Hello", "Trois"))
	suite.ageMissingWants(t)
	suite.runJob(t)
	if calls != 4 {
		t.Fatalf("both runs made %d requests; want 4", calls)
	}
	suite.count(t, "history WHERE event='subtitle_translated'", 3)
	suite.count(t, "issues", 0)
}
