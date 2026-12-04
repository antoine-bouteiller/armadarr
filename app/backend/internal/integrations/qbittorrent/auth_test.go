package qbittorrent_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

const (
	login      = "/api/v2/auth/login"
	categories = "/api/v2/torrents/categories"
)

// sessions is a stub login service that issues a new session value on every login and
// only accepts the latest one.
type sessions struct {
	mu     sync.Mutex
	logins int
	delay  time.Duration
}

func (s *sessions) login(w http.ResponseWriter, _ *http.Request) {
	time.Sleep(s.delay)

	s.mu.Lock()
	s.logins++
	value := fmt.Sprintf("token%d", s.logins)
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{Name: "QBT_SID_9999", Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}) //nolint:gosec // the stub serves plain HTTP
	_, _ = w.Write([]byte("Ok."))
}

func (s *sessions) valid(r *http.Request) bool {
	cookie, err := r.Cookie("QBT_SID_9999")
	if err != nil {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return cookie.Value == fmt.Sprintf("token%d", s.logins)
}

func (s *sessions) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.logins
}

func TestLoginSendsCredentialsAndReusesTheCookie(t *testing.T) {
	t.Parallel()

	s := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, s.login)
	mux.HandleFunc(categories, func(w http.ResponseWriter, r *http.Request) {
		if !s.valid(r) {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		writeJSON(w, map[string]any{})
	})
	srv, rec := newStub(t, mux)
	c := newClient(t, srv.URL, "admin", "p@ss word")

	for range 2 {
		if _, err := c.Categories(t.Context()); err != nil {
			t.Fatalf("Categories: %v", err)
		}
	}

	if got := rec.count(login); got != 1 {
		t.Fatalf("logins = %d, want 1", got)
	}

	loginReq := rec.last(login)
	if loginReq.Form.Get("username") != "admin" || loginReq.Form.Get("password") != "p@ss word" {
		t.Fatalf("login form = %v", loginReq.Form)
	}

	if loginReq.Referer != srv.URL {
		t.Fatalf("login Referer = %q, want %q", loginReq.Referer, srv.URL)
	}

	if got := rec.last(categories).Cookies["QBT_SID_9999"]; got != "token1" {
		t.Fatalf("cookie on request = %q, want token1", got)
	}
}

func TestForbiddenTriggersOneLoginAndOneRetry(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	s := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, s.login)
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		writeJSON(w, map[string]any{"rid": 1, "full_update": true, "torrents": map[string]any{hashA: torrentA()}})
	})
	srv, rec := newStub(t, mux)

	got, err := newClient(t, srv.URL, "admin", "pw").Sync(t.Context())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if len(got) != 1 {
		t.Fatalf("torrents = %+v", got)
	}

	want := []string{"POST " + login, "GET " + maindata, "POST " + login, "GET " + maindata}
	if !slices.Equal(rec.summary(), want) {
		t.Fatalf("requests = %v, want %v", rec.summary(), want)
	}

	if cookie := rec.last(maindata).Cookies["QBT_SID_9999"]; cookie != "token2" {
		t.Fatalf("retry cookie = %q, want token2", cookie)
	}
}

func TestRepeatedForbiddenIsUnauthorized(t *testing.T) {
	t.Parallel()

	sessions := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, sessions.login)
	var calls atomic.Int32
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		switch calls.Add(1) {
		case 1, 4:
			writeJSON(w, map[string]any{"rid": 7, "full_update": true})
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	})
	srv, rec := newStub(t, mux)

	client := newClient(t, srv.URL, "admin", "pw")
	if _, err := client.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, err := client.Sync(t.Context())
	wantReason(t, err, qbittorrent.Unauthorized)
	if _, err := client.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	var rids []string
	for _, req := range rec.all() {
		if req.Path == maindata {
			rids = append(rids, req.Query.Get("rid"))
		}
	}
	if !slices.Equal(rids, []string{"0", "7", "7", "0"}) || sessions.count() != 2 {
		t.Fatalf("maindata rids = %v, logins = %d; want [0 7 7 0] and two logins", rids, sessions.count())
	}
}

func TestRejectedLoginIsUnauthorizedAndSendsNothingElse(t *testing.T) {
	t.Parallel()

	cases := map[string]http.HandlerFunc{
		"wrong credentials": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Fails.")) },
		"banned address":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
	}

	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			mux := http.NewServeMux()
			mux.HandleFunc(login, handler)
			srv, rec := newStub(t, mux)

			_, err := newClient(t, srv.URL, "admin", "hunter2").Sync(t.Context())
			wantReason(t, err, qbittorrent.Unauthorized)

			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("error leaks the password: %v", err)
			}

			if !slices.Equal(rec.summary(), []string{"POST " + login}) {
				t.Fatalf("requests = %v, want only the login", rec.summary())
			}
		})
	}
}

func TestNoUsernameSendsNoLogin(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(categories, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, map[string]any{}) })
	srv, rec := newStub(t, mux)

	if _, err := newClient(t, srv.URL, "", "").Categories(t.Context()); err != nil {
		t.Fatalf("Categories: %v", err)
	}

	if rec.count(login) != 0 {
		t.Fatalf("requests = %v, want no login", rec.summary())
	}
}

func TestConcurrentCallsLogInOnce(t *testing.T) {
	t.Parallel()

	sessions := &sessions{delay: 30 * time.Millisecond}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, sessions.login)
	mux.HandleFunc(categories, func(w http.ResponseWriter, r *http.Request) {
		if !sessions.valid(r) {
			w.WriteHeader(http.StatusForbidden)

			return
		}

		writeJSON(w, map[string]any{})
	})
	srv, _ := newStub(t, mux)
	client := newClient(t, srv.URL, "admin", "pw")

	runConcurrently(t, 8, func() error { _, err := client.Categories(t.Context()); return err })

	if got := sessions.count(); got != 1 {
		t.Fatalf("logins after first burst = %d, want 1", got)
	}

	// The stub forgets the session: every caller holding the old cookie is refused, and they
	// must share one new login.
	sessions.mu.Lock()
	sessions.logins++
	sessions.mu.Unlock()

	runConcurrently(t, 8, func() error { _, err := client.Categories(t.Context()); return err })

	if got := sessions.count(); got != 3 {
		t.Fatalf("logins after expiry = %d, want 3 (one shared re-login)", got)
	}
}

func TestWaitingForLoginHonoursContext(t *testing.T) {
	t.Parallel()

	var (
		started  = make(chan struct{})
		release  = make(chan struct{})
		loggedIn atomic.Int32
	)

	sessions := &sessions{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+login, func(w http.ResponseWriter, r *http.Request) {
		if loggedIn.Add(1) == 1 {
			close(started)
		}

		<-release
		sessions.login(w, r)
	})
	mux.HandleFunc(categories, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, map[string]any{}) })
	srv, _ := newStub(t, mux)
	client := newClient(t, srv.URL, "admin", "pw")

	first := make(chan error, 1)

	go func() { _, err := client.Categories(t.Context()); first <- err }()

	<-started

	ctx, cancel := context.WithCancel(t.Context())
	second := make(chan error, 1)

	go func() { _, err := client.Categories(ctx); second <- err }()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-second:
		wantReason(t, err, qbittorrent.Unreachable)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want it to wrap context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("cancelled call still waits for the login held by another call")
	}

	close(release)

	if err := <-first; err != nil {
		t.Fatalf("first call: %v", err)
	}

	if got := sessions.count(); got != 1 {
		t.Fatalf("logins = %d, want 1", got)
	}
}

func runConcurrently(t *testing.T, count int, call func() error) {
	t.Helper()

	var wg sync.WaitGroup

	errs := make(chan error, count)

	for range count {
		wg.Go(func() { errs <- call() })
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("call failed: %v", err)
		}
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	t.Parallel()

	var elsewhere atomic.Int32

	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)

	redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", other.URL+r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})

	for _, user := range []string{"", "admin"} {
		t.Run("user="+user, func(t *testing.T) {
			srv, _ := newStub(t, redirect)
			c := newClient(t, srv.URL, user, "hunter2")

			_, err := c.Sync(t.Context())
			wantReason(t, err, qbittorrent.InvalidResponse)

			err = c.Delete(t.Context(), []string{hashA}, true)
			wantReason(t, err, qbittorrent.InvalidResponse)

			if strings.Contains(err.Error(), other.URL) {
				t.Fatalf("error exposes the redirect target: %v", err)
			}

			if got := elsewhere.Load(); got != 0 {
				t.Fatalf("redirect target received %d requests", got)
			}
		})
	}
}

func TestMalformedRedirectDoesNotExposeLocation(t *testing.T) {
	t.Parallel()

	srv, _ := newStub(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[s3cret-location")
		w.WriteHeader(http.StatusFound)
	}))

	_, err := newClient(t, srv.URL, "", "").Categories(t.Context())
	wantReason(t, err, qbittorrent.Unreachable)

	if strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("error exposes the Location header: %v", err)
	}
}

func TestErrorsDoNotExposeBodiesOrInput(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc(login, func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "x", HttpOnly: true, SameSite: http.SameSiteLaxMode}) //nolint:gosec // the stub serves plain HTTP
	})
	mux.HandleFunc(maindata, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret-body"))
	})
	mux.HandleFunc(categories, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret-garbage")) })
	srv, _ := newStub(t, mux)
	c := newClient(t, srv.URL+"/", "admin", "hunter2")

	_, err1 := c.Sync(t.Context())
	_, err2 := c.Categories(t.Context())

	for _, err := range []error{err1, err2} {
		if err == nil {
			t.Fatal("expected an error")
		}

		for _, leak := range []string{"secret-body", "secret-garbage", "hunter2", srv.URL} {
			if strings.Contains(err.Error(), leak) {
				t.Fatalf("error %q contains %q", err, leak)
			}
		}
	}
}

func TestNewRejectsUnusableBaseURL(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"",
		"qbittorrent:8080",
		"ftp://host:21",
		"http://",
		"http://user:s3cret@host:8080",
		"http://host:8080/?token=s3cret",
		"http://host:8080/#s3cret",
		"http://host:8080/%zz-s3cret",
	} {
		_, err := qbittorrent.New(qbittorrent.Config{BaseURL: raw})
		if err == nil {
			t.Errorf("New(%q) succeeded", raw)

			continue
		}

		if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("New(%q) error exposes its input: %v", raw, err)
		}
	}
}

func TestNewAcceptsPathPrefix(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/qbt/api/v2/torrents/categories", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, map[string]any{}) })
	srv, _ := newStub(t, mux)

	for _, base := range []string{srv.URL + "/qbt", srv.URL + "/qbt/"} {
		if _, err := newClient(t, base, "", "").Categories(t.Context()); err != nil {
			t.Fatalf("Categories via %q: %v", base, err)
		}
	}
}
