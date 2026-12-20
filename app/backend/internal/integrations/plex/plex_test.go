package plex_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

const clientID = "stable-client"

func checkRequest(t *testing.T, r *http.Request, method, path, token string, query url.Values) {
	t.Helper()
	if r.Method != method || r.URL.Path != path || r.URL.Query().Encode() != query.Encode() {
		t.Errorf("request = %s %s, want %s %s query %v", r.Method, r.URL, method, path, query)
	}
	for name, want := range map[string]string{
		"Accept":                   "application/json",
		"X-Plex-Product":           "Armadarr",
		"X-Plex-Client-Identifier": clientID,
		"X-Plex-Token":             token,
	} {
		if got := r.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestPINSignIn(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/pins":
			checkRequest(t, r, "POST", "/api/v2/pins", "", url.Values{"strong": {"true"}})
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":8241,"code":"a+b&c","expiresAt":"2026-12-19T10:05:00Z","authToken":null}`)
		case "/api/v2/pins/8241":
			checkRequest(t, r, "GET", "/api/v2/pins/8241", "", nil)
			if polls.Add(1) == 1 {
				fmt.Fprint(w, `{"id":8241,"authToken":null}`)
			} else {
				fmt.Fprint(w, `{"id":8241,"authToken":"account-token"}`)
			}
		default:
			t.Errorf("unexpected sign-in request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.New(server.URL, server.Client())

	pin, err := client.CreatePIN(t.Context(), clientID)
	if err != nil {
		t.Fatal(err)
	}
	if pin.ID != 8241 || !pin.ExpiresAt.Equal(time.Date(2026, 12, 19, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("unexpected PIN: %+v", pin)
	}
	authURL, err := url.Parse(plex.AuthURL(clientID, pin.Code))
	if err != nil {
		t.Fatal(err)
	}
	query, err := url.ParseQuery(strings.TrimPrefix(authURL.EscapedFragment(), "?"))
	if err != nil || authURL.Scheme != "https" || authURL.Host != "app.plex.tv" || authURL.Path != "/auth" ||
		query.Get("clientID") != clientID || query.Get("code") != "a+b&c" || query.Get("context[device][product]") != "Armadarr" {
		t.Fatalf("unexpected Plex auth URL: %s", authURL)
	}
	for _, want := range []string{"", "account-token"} {
		checked, err := client.CheckPIN(t.Context(), clientID, pin.ID)
		if err != nil || checked.AuthToken != want {
			t.Fatalf("checking PIN: got token %q and error %v, want token %q", checked.AuthToken, err, want)
		}
	}
}

func TestSwitchErrorsDoNotExposeSecretsOrFollowRedirects(t *testing.T) {
	const pin = "private-pin-1234"
	const token = "private-account-token"
	var redirects atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirects.Add(1)
	}))
	defer destination.Close()
	tests := []struct {
		name       string
		status     int
		body       string
		wantStatus bool
	}{
		{"rejected", http.StatusUnauthorized, `reflected ` + pin + ` ` + token, true},
		{"redirect", http.StatusTemporaryRedirect, `reflected ` + pin + ` ` + token, true},
		{"invalid JSON", http.StatusOK, `<private ` + pin + ` ` + token + `>`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkRequest(t, r, "POST", "/api/v2/home/users/user-uuid/switch", token, url.Values{"pin": {pin}})
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", destination.URL+"/?pin="+pin)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			_, err := plex.New(server.URL, server.Client()).SwitchUser(t.Context(), clientID, token, "user-uuid", pin)
			checkSafeError(t, err, pin, token)
			var status *plex.HTTPError
			if errors.As(err, &status) != tc.wantStatus || tc.wantStatus && status.StatusCode != tc.status {
				t.Errorf("unexpected classification: %v", err)
			}
		})
	}
	if got := redirects.Load(); got != 0 {
		t.Errorf("redirect destination received %d requests", got)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestTransportErrorDoesNotExposeRequestOrCause(t *testing.T) {
	const pin, token = "private-pin-1234", "private-account-token"
	client := &http.Client{Transport: failingTransport{errors.New("transport reflected " + token)}}
	_, err := plex.New("https://plex.example", client).SwitchUser(t.Context(), clientID, token, "user-uuid", pin)
	checkSafeError(t, err, pin, token)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = plex.New("https://plex.example", nil).SwitchUser(ctx, clientID, token, "user-uuid", pin)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled request error = %v", err)
	}
	checkSafeError(t, err, pin, token)
}

func checkSafeError(t *testing.T, err error, pin, token string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected Plex error")
	}
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if strings.Contains(cause.Error(), pin) || strings.Contains(cause.Error(), token) {
			t.Errorf("Plex error exposed a credential: %v", cause)
		}
	}
}

func TestDiscoverResourcesAndHomeUsers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/home/users":
			checkRequest(t, r, "GET", "/api/v2/home/users", "A", nil)
			fmt.Fprint(w, `{"size":2,"users":[{"id":41,"uuid":"68f2fd13","title":"Owner","admin":true,"protected":false},{"id":163,"uuid":"16ab106c","title":"Member","admin":false,"protected":true}]}`)
		case "/api/v2/home/users/16ab106c/switch":
			checkRequest(t, r, "POST", "/api/v2/home/users/16ab106c/switch", "A", url.Values{"pin": {"1234"}})
			fmt.Fprint(w, `{"id":163,"uuid":"16ab106c","authToken":"W"}`)
		case "/api/v2/home/users/unprotected-uuid/switch":
			checkRequest(t, r, "POST", "/api/v2/home/users/unprotected-uuid/switch", "A", nil)
			fmt.Fprint(w, `{"id":52,"uuid":"unprotected-uuid","authToken":"X"}`)
		case "/api/v2/resources":
			switch r.Header.Get("X-Plex-Token") {
			case "A":
				checkRequest(t, r, "GET", "/api/v2/resources", "A", url.Values{"includeHttps": {"1"}})
				fmt.Fprint(w, `[{"name":"Shared","clientIdentifier":"other-server","provides":"server","owned":false},{"name":"NAS","clientIdentifier":"machine","provides":"server","owned":true,"accessToken":"S","connections":[{"uri":"https://relay.example:32400","relay":true,"local":false},{"uri":"http://192.168.1.10:32400","relay":false,"local":true}]}]`)
			case "W":
				checkRequest(t, r, "GET", "/api/v2/resources", "W", url.Values{"includeHttps": {"1"}})
				fmt.Fprint(w, `[{"name":"NAS","clientIdentifier":"machine","provides":"server","owned":false,"accessToken":"U"}]`)
			default:
				t.Errorf("unexpected resources token: %q", r.Header.Get("X-Plex-Token"))
				w.WriteHeader(http.StatusUnauthorized)
			}
		default:
			t.Errorf("unexpected discovery request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := plex.New(server.URL, server.Client())

	users, err := client.ListHomeUsers(t.Context(), clientID, "A")
	if err != nil || len(users) != 2 {
		t.Fatalf("list home users = %+v, %v", users, err)
	}
	if got, want := users[0], (plex.HomeUser{UUID: "68f2fd13", Title: "Owner", Admin: true}); got != want {
		t.Errorf("owner = %+v, want %+v", got, want)
	}
	if got, want := users[1], (plex.HomeUser{UUID: "16ab106c", Title: "Member", Protected: true}); got != want {
		t.Errorf("member = %+v, want %+v", got, want)
	}
	resources, err := client.ListResources(t.Context(), clientID, "A")
	if err != nil || len(resources) != 2 {
		t.Fatalf("list account resources = %+v, %v", resources, err)
	}
	if resources[0].Owned || resources[0].Name != "Shared" {
		t.Errorf("shared resource = %+v", resources[0])
	}
	nas := resources[1]
	if !nas.Owned || nas.Name != "NAS" || nas.ClientIdentifier != "machine" || nas.Provides != "server" || nas.AccessToken != "S" {
		t.Errorf("owned resource = %+v", nas)
	}
	if len(nas.Connections) != 2 || nas.Connections[0] != (plex.Connection{URI: "https://relay.example:32400", Relay: true}) ||
		nas.Connections[1] != (plex.Connection{URI: "http://192.168.1.10:32400", Local: true}) {
		t.Errorf("connections = %+v", nas.Connections)
	}
	switched, err := client.SwitchUser(t.Context(), clientID, "A", users[1].UUID, "1234")
	if err != nil || switched != "W" {
		t.Fatalf("switch protected user = %q, %v", switched, err)
	}
	resources, err = client.ListResources(t.Context(), clientID, switched)
	if err != nil || len(resources) != 1 || resources[0].ClientIdentifier != nas.ClientIdentifier || resources[0].AccessToken != "U" {
		t.Fatalf("list switched resources = %+v, %v", resources, err)
	}
	if token, err := client.SwitchUser(t.Context(), clientID, "A", "unprotected-uuid", ""); err != nil || token != "X" {
		t.Fatalf("switch without a PIN = %q, %v", token, err)
	}
}

func TestReadServerIdentityWithoutAToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkRequest(t, r, "GET", "/identity", "", nil)
		fmt.Fprint(w, `{"MediaContainer":{"size":0,"claimed":true,"machineIdentifier":"server-machine"}}`)
	}))
	defer server.Close()
	identity, err := plex.New(server.URL, nil).Identity(t.Context(), clientID)
	if err != nil || identity.MachineIdentifier != "server-machine" {
		t.Fatalf("identity = %+v, %v", identity, err)
	}
}
