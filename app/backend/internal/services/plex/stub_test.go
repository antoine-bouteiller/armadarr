package plex_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	firstPINID       int64 = 4_000_000_001
	pinCode                = "code+a&b"
	homePIN                = "1234"
	wrongPIN               = "9876"
	accountToken           = "fixture-account-token"
	relinkedToken          = "fixture-relinked-account-token"
	switchedToken          = "fixture-switched-account-token"
	serverToken            = "fixture-server-token"
	otherServerToken       = "fixture-other-server-token"
	sharedToken            = "fixture-shared-server-token"
	userToken              = "fixture-user-server-token"
	mainServer             = "machine-main"
	otherServer            = "machine-other"
	sharedServer           = "machine-shared"
	ownerUUID              = "home-owner"
	managedUUID            = "home-managed"
)

type stubOptions struct {
	approvedToken    string
	startStatus      int
	resourcesStatus  int
	expired          bool
	missingUserGrant bool
	wrongIdentity    bool
}

type plexStub struct {
	account, pms *httptest.Server
	expiresAt    time.Time
	options      atomic.Pointer[stubOptions]

	mu          sync.Mutex
	pinClients  []string
	identities  []string
	switchedPIN []string
}

func newPlexStub(t *testing.T) *plexStub {
	t.Helper()
	stub := &plexStub{expiresAt: time.Now().UTC().Truncate(time.Second).Add(5 * time.Minute)}
	stub.configure(stubOptions{})
	stub.pms = httptest.NewServer(http.HandlerFunc(stub.servePMS))
	t.Cleanup(stub.pms.Close)
	stub.account = httptest.NewServer(http.HandlerFunc(stub.serveAccount))
	t.Cleanup(stub.account.Close)
	return stub
}

func (s *plexStub) configure(options stubOptions) { s.options.Store(&options) }

func (s *plexStub) history() (pinClients, identities, switchedPIN []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.pinClients...), append([]string(nil), s.identities...), append([]string(nil), s.switchedPIN...)
}

func (s *plexStub) serveAccount(w http.ResponseWriter, r *http.Request) {
	options := s.options.Load()
	token := r.Header.Get("X-Plex-Token")
	w.Header().Set("Content-Type", "application/json")
	if suffix, ok := strings.CutPrefix(r.URL.Path, "/api/v2/pins/"); ok && r.Method == http.MethodGet {
		id, err := strconv.ParseInt(suffix, 10, 64)
		s.mu.Lock()
		index := id - firstPINID
		valid := err == nil && index >= 0 && index < int64(len(s.pinClients)) && token == "" && r.Header.Get("X-Plex-Client-Identifier") == s.pinClients[index]
		s.mu.Unlock()
		if !valid {
			http.NotFound(w, r)
			return
		}
		var approval any
		if options.approvedToken != "" {
			approval = options.approvedToken
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "authToken": approval})
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /api/v2/pins":
		if options.startStatus != 0 {
			http.Error(w, accountToken, options.startStatus)
			return
		}
		clientID := r.Header.Get("X-Plex-Client-Identifier")
		if clientID == "" || r.URL.Query().Get("strong") != "true" || token != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		id := firstPINID + int64(len(s.pinClients))
		s.pinClients = append(s.pinClients, clientID)
		s.mu.Unlock()
		expires := s.expiresAt
		if options.expired {
			expires = time.Now().UTC().Add(-time.Minute)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "code": pinCode, "expiresAt": expires})
	case "GET /api/v2/resources":
		if options.resourcesStatus != 0 {
			http.Error(w, accountToken, options.resourcesStatus)
			return
		}
		s.serveResources(w, token, options)
	case "GET /api/v2/home/users":
		if !isAccountToken(token) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Plex's order is deliberately not the display order.
		fmt.Fprint(w, `{"users":[{"uuid":"home-managed","title":"Managed","protected":true},{"uuid":"home-owner","title":"Owner","admin":true}]}`)
	case "POST /api/v2/home/users/" + managedUUID + "/switch":
		pin := r.URL.Query().Get("pin")
		s.mu.Lock()
		s.switchedPIN = append(s.switchedPIN, pin)
		s.mu.Unlock()
		if !isAccountToken(token) || pin != homePIN {
			http.Error(w, pin+" "+token, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"authToken": switchedToken})
	case "POST /api/v2/home/users/" + ownerUUID + "/switch":
		if !isAccountToken(token) || r.URL.Query().Has("pin") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"authToken": token})
	default:
		http.NotFound(w, r)
	}
}

func isAccountToken(token string) bool { return token == accountToken || token == relinkedToken }

func (s *plexStub) serveResources(w http.ResponseWriter, token string, options *stubOptions) {
	if token == switchedToken {
		if options.missingUserGrant {
			_ = json.NewEncoder(w).Encode([]any{resource(otherServer, "Second NAS", otherServerToken, false, nil)})
			return
		}
		_ = json.NewEncoder(w).Encode([]any{resource(mainServer, "NAS", userToken, false, nil)})
		return
	}
	if !isAccountToken(token) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	connections := []any{
		s.connection("remote", false, false),
		s.connection("relay", true, true),
		s.connection("refused", true, false),
		s.connection("wrong", true, false),
		s.connection("main", true, false),
	}
	if options.wrongIdentity {
		connections = []any{s.connection("wrong", true, false)}
	}
	_ = json.NewEncoder(w).Encode([]any{
		resource(sharedServer, "Shared", sharedToken, false, nil),
		resource(mainServer, "NAS", serverToken, true, connections),
		resource(otherServer, "Second NAS", otherServerToken, true, []any{s.connection("other", true, false)}),
	})
}

func resource(id, name, token string, owned bool, connections []any) map[string]any {
	return map[string]any{"clientIdentifier": id, "name": name, "accessToken": token, "owned": owned, "provides": "server", "connections": connections}
}

func (s *plexStub) connection(name string, local, relay bool) map[string]any {
	return map[string]any{"uri": s.pms.URL + "/" + name, "local": local, "relay": relay}
}

func (s *plexStub) servePMS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.identities = append(s.identities, r.URL.Path)
	s.mu.Unlock()
	if r.Method != http.MethodGet || r.Header.Get("X-Plex-Token") != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var machine string
	switch r.URL.Path {
	case "/refused/identity":
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case "/wrong/identity":
		machine = "another-machine"
	case "/main/identity", "/remote/identity", "/relay/identity":
		machine = mainServer
	case "/other/identity":
		machine = otherServer
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"MediaContainer": map[string]string{"machineIdentifier": machine}})
}
