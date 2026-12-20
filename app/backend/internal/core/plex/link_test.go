package plex

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckExpiresPendingPINAtDeadline(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Minute)
	account := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v2/pins" {
			t.Errorf("expired attempt made an account request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `{"id":42,"code":"pending-pin","expiresAt":%q}`, expiresAt.Format(time.RFC3339))
	}))
	t.Cleanup(account.Close)
	domain := newDomain(t, account.URL)
	domain.now = func() time.Time { return now }

	attempt, err := domain.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now = expiresAt
	if _, linked, err := domain.Check(t.Context(), attempt.PINID); linked || !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("check at deadline: linked=%v, err=%v; want expired attempt", linked, err)
	}
	if _, _, err := domain.Check(t.Context(), attempt.PINID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("check after expiry: err=%v, want ErrNotFound", err)
	}
}

func TestCheckRetriesPendingPINAfterPlexFailure(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	var polls atomic.Int32
	account := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v2/pins":
			fmt.Fprint(w, `{"id":42,"code":"pending-pin","expiresAt":"2026-12-19T10:01:00Z"}`)
		case "GET /api/v2/pins/42":
			if polls.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"id":42,"authToken":"fixture-account-token"}`)
		default:
			t.Errorf("unexpected account request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(account.Close)
	domain := newDomain(t, account.URL)
	domain.now = func() time.Time { return now }

	attempt, err := domain.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, linked, err := domain.Check(t.Context(), attempt.PINID); linked || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("check during Plex failure: linked=%v, err=%v; want unavailable", linked, err)
	}
	if link, linked, err := domain.Check(t.Context(), attempt.PINID); err != nil || !linked || !link.AccountLinked {
		t.Fatalf("retry of the same PIN: link=%+v, linked=%v, err=%v; want linked", link, linked, err)
	}
}

func TestSelectFallsBackToFirstReachableNonRelayRemote(t *testing.T) {
	var mu sync.Mutex
	var probes []string
	var account *httptest.Server
	account = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/resources":
			base := account.URL
			fmt.Fprintf(w, `[{"name":"NAS","clientIdentifier":"nas","owned":true,"provides":"server","accessToken":"server-token","connections":[
				{"uri":%q,"relay":true},{"uri":%q},{"uri":%q,"local":true},{"uri":%q}
			]}]`, base+"/relay", base+"/remote-first", base+"/local", base+"/remote-second")
		case "/api/v2/home/users":
			fmt.Fprint(w, `{"users":[{"uuid":"owner","title":"Owner","admin":true}]}`)
		case "/local/identity", "/relay/identity", "/remote-first/identity", "/remote-second/identity":
			mu.Lock()
			probes = append(probes, r.URL.Path)
			mu.Unlock()
			if r.URL.Path == "/local/identity" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"MediaContainer":{"machineIdentifier":"nas"}}`)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	account.Start()
	t.Cleanup(account.Close)
	domain := newDomain(t, account.URL)
	ctx := t.Context()
	if err := domain.store.save(ctx, config{ClientIdentifier: "client", AccountToken: "fixture-account-token", LinkedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	link, err := domain.Select(ctx, "nas", "owner", "")
	if err != nil || link.ServerName != "NAS" {
		t.Fatalf("select: link=%+v, err=%v; want reachable server NAS", link, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/local/identity", "/remote-first/identity"}; !slices.Equal(probes, want) {
		t.Fatalf("identity probes = %v; want %v", probes, want)
	}
}
