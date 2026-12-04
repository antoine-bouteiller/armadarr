package qbittorrent_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashC = "cccccccccccccccccccccccccccccccccccccccc"
)

// request is what the stub saw of one HTTP request.
type request struct {
	Method    string
	Path      string
	Referer   string
	Query     url.Values
	Form      url.Values
	Cookies   map[string]string
	Files     map[string][]byte
	FileParts int
}

func (r request) String() string { return r.Method + " " + r.Path }

// recorder remembers every request that reaches the stub.
type recorder struct {
	mu   sync.Mutex
	reqs []request
}

func (rc *recorder) all() []request {
	rc.mu.Lock()
	defer rc.mu.Unlock()

	return append([]request(nil), rc.reqs...)
}

func (rc *recorder) summary() []string {
	var out []string
	for _, r := range rc.all() {
		out = append(out, r.String())
	}

	return out
}

func (rc *recorder) count(path string) int {
	count := 0

	for _, r := range rc.all() {
		if r.Path == path {
			count++
		}
	}

	return count
}

func (rc *recorder) last(path string) request {
	all := rc.all()
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Path == path {
			return all[i]
		}
	}

	return request{}
}

// newStub serves handler over real HTTP and records each request first.
func newStub(t *testing.T, handler http.Handler) (*httptest.Server, *recorder) {
	t.Helper()

	recorded := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(32 << 20)

		seen := request{
			Method:  r.Method,
			Path:    r.URL.Path,
			Referer: r.Header.Get("Referer"),
			Query:   r.URL.Query(),
			Form:    r.PostForm,
			Cookies: map[string]string{},
			Files:   map[string][]byte{},
		}
		for _, c := range r.Cookies() {
			seen.Cookies[c.Name] = c.Value
		}

		if r.MultipartForm != nil {
			seen.Form = url.Values(r.MultipartForm.Value)
			for name, parts := range r.MultipartForm.File {
				seen.FileParts += len(parts)
				file, err := parts[0].Open()
				if err != nil {
					t.Errorf("open part: %v", err)

					continue
				}

				data, err := io.ReadAll(file)
				_ = file.Close()

				if err != nil {
					t.Errorf("read part: %v", err)

					continue
				}

				seen.Files[name] = data
			}
		}

		recorded.mu.Lock()
		recorded.reqs = append(recorded.reqs, seen)
		recorded.mu.Unlock()

		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	return srv, recorded
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func newClient(t *testing.T, base, user, pass string) *qbittorrent.Client {
	t.Helper()

	c, err := qbittorrent.New(qbittorrent.Config{BaseURL: base, Username: user, Password: pass})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return c
}

func wantReason(t *testing.T, err error, want qbittorrent.ErrorReason) {
	t.Helper()

	var apiErr *qbittorrent.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v (%T), want *qbittorrent.Error", err, err)
	}

	if apiErr.Reason != want {
		t.Fatalf("reason = %v, want %v (err: %v)", apiErr.Reason, want, err)
	}
}
