package providers

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestOpenSubtitlesSavedTestUsesFreshLoginAndRecordsRefresh(t *testing.T) {
	store, pool, _ := openStore(t)
	var requests []string
	var logins, lookups int
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		if req.Header.Get("Api-Key") != "dummy-key" || req.UserAgent() != "Armadarr" {
			t.Error("missing application identity")
		}
		switch req.URL.String() {
		case openSubtitlesAPI + "login":
			logins++
			body, err := io.ReadAll(req.Body)
			must(t, err)
			var login map[string]string
			must(t, json.Unmarshal(body, &login))
			if req.Method != http.MethodPost || req.Header.Get("Authorization") != "" || len(login) != 2 ||
				login["username"] != "dummy-user" || login["password"] != "dummy-password" {
				t.Error("login did not submit only the saved credentials")
			}
			switch logins {
			case 1:
				return openSubtitlesResponse(req, 401, `{"message":"dummy-user"}`), nil
			case 2:
				return openSubtitlesResponse(req, 200, `{"token":"dummy-fresh","user":{"user_id":77}}`), nil
			case 3:
				return openSubtitlesResponse(req, 200, `{"token":"dummy-old","user":{"user_id":77}}`), nil
			case 4:
				return openSubtitlesResponse(req, 200, `{"token":"dummy-new","user":{"user_id":77},"base_url":"unqualified.invalid"}`), nil
			}
		case openSubtitlesAPI + "infos/user":
			lookups++
			if lookups > 3 || req.Method != http.MethodGet || req.Header.Get("Authorization") != []string{"Bearer dummy-fresh", "Bearer dummy-old", "Bearer dummy-new"}[lookups-1] {
				t.Fatal("lookup did not use its login's bearer token")
			}
			if lookups == 1 {
				return openSubtitlesResponse(req, 200, `{"data":{"user_id":77,"allowed_downloads":6,"remaining_downloads":6,"downloads_count":0}}`), nil
			}
			return openSubtitlesResponse(req, 401, `{"message":"dummy-new"}`), nil
		}
		t.Fatalf("unexpected test hop: %s", req.URL)
		return nil, nil
	})}
	domain := New(store, []Driver{OpenSubtitlesDriver{}}, Clients{Direct: client})
	account := updateAccount(t, domain, OpenSubtitlesCom, Change{Credentials: &Credentials{
		APIKey: "dummy-key", Username: "dummy-user", Password: "dummy-password",
	}})
	for index, failure := range []Failure{Unauthorized, "", Unauthorized} {
		if index == 1 {
			_, err := domain.Update(t.Context(), account.ID, Change{Enabled: new(true), Settings: &Settings{UseHash: false}})
			must(t, err)
		}
		outcome, err := domain.Test(t.Context(), account.ID)
		must(t, err)
		if !outcome.Attempted || outcome.Failure != failure {
			t.Fatalf("test %d outcome = %+v, want %q", index, outcome, failure)
		}
		encoded, err := json.Marshal(outcome)
		must(t, err)
		if strings.Contains(string(encoded), "dummy-") {
			t.Fatal("test outcome exposed account data")
		}
	}
	if !slices.Equal(requests, []string{
		openSubtitlesAPI + "login",
		openSubtitlesAPI + "login", openSubtitlesAPI + "infos/user",
		openSubtitlesAPI + "login", openSubtitlesAPI + "infos/user", openSubtitlesAPI + "login", openSubtitlesAPI + "infos/user",
	}) {
		t.Fatalf("test hops = %v", requests)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{
		"auth:unauthorized", "test:unauthorized", "auth:", "test:", "auth:", "auth:", "test:unauthorized",
	}) {
		t.Fatalf("test rows = %v", got)
	}
	if len(issueList(t, pool)) != 0 {
		t.Fatal("isolated test failures raised an issue")
	}
}

func TestOpenSubtitlesAnonymousTestChecksOnlyTheAPIKey(t *testing.T) {
	store, _, _ := openStore(t)
	var requests []string
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		if req.Method != http.MethodGet || req.Header.Get("Api-Key") != "dummy-key" || req.Header.Get("Authorization") != "" {
			t.Error("anonymous test did not use only the application identity")
		}
		if len(requests) == 1 {
			return openSubtitlesResponse(req, 200, `{"data":{"output_formats":["srt"]}}`), nil
		}
		return openSubtitlesResponse(req, 403, `{"message":"dummy-key"}`), nil
	})}
	domain := New(store, []Driver{OpenSubtitlesDriver{}}, Clients{Direct: client})
	account := updateAccount(t, domain, OpenSubtitlesCom, Change{Credentials: &Credentials{APIKey: "dummy-key"}})
	for index, failure := range []Failure{"", Unauthorized} {
		outcome, err := domain.Test(t.Context(), account.ID)
		must(t, err)
		if !outcome.Attempted || outcome.Failure != failure {
			t.Fatalf("test %d outcome = %+v, want %q", index, outcome, failure)
		}
	}
	if !slices.Equal(requests, []string{openSubtitlesAPI + "infos/formats", openSubtitlesAPI + "infos/formats"}) {
		t.Fatalf("test hops = %v", requests)
	}
}

func TestOpenSubtitlesDownloadTokenStaysInItsSessionAndTestIsFresh(t *testing.T) {
	tokens := []string{"dummy-first-account", "dummy-second-account", "dummy-test"}
	var logins int
	var wantToken string
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case openSubtitlesAPI + "login":
			if logins == len(tokens) {
				t.Fatal("download did not reuse its existing bearer")
			}
			token := tokens[logins]
			logins++
			return openSubtitlesResponse(req, 200, `{"token":"`+token+`","user":{"user_id":77}}`), nil
		case openSubtitlesAPI + "download", openSubtitlesAPI + "infos/user":
			if req.Header.Get("Authorization") != "Bearer "+wantToken {
				t.Fatal("request did not use its own operation's bearer")
			}
			if req.Method == http.MethodGet {
				return openSubtitlesResponse(req, 200, `{"data":{"user_id":77}}`), nil
			}
			return openSubtitlesResponse(req, 200, `{"link":"`+openSubtitlesContent+`"}`), nil
		case openSubtitlesContent:
			return openSubtitlesResponse(req, 200, validSRT), nil
		default:
			t.Fatal("unexpected request target")
			return nil, nil
		}
	})}
	first := openSubtitlesFixtureSession(t, `{}`, openSubtitlesAccount, client)
	second := openSubtitlesFixtureSession(t, `{}`, openSubtitlesAccount, client)
	candidate := Candidate{ID: "42"}
	wantToken = tokens[0]
	_, err := first.Download(t.Context(), candidate)
	must(t, err)
	wantToken = tokens[1]
	_, err = second.Download(t.Context(), candidate)
	must(t, err)
	wantToken = tokens[2]
	must(t, first.Test(t.Context()))
	wantToken = tokens[0]
	_, err = first.Download(t.Context(), candidate)
	must(t, err)
	if logins != len(tokens) {
		t.Fatalf("got %d logins, want %d", logins, len(tokens))
	}
}

func TestOpenSubtitlesBearerLookupRejectsRedirect(t *testing.T) {
	var hops int
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		hops++
		switch req.URL.String() {
		case openSubtitlesAPI + "login":
			return openSubtitlesResponse(req, 200, `{"token":"dummy-token","user":{"user_id":77}}`), nil
		case openSubtitlesAPI + "infos/user":
			if req.Header.Get("Authorization") != "Bearer dummy-token" {
				t.Fatal("lookup did not carry its bearer token")
			}
			res := openSubtitlesResponse(req, http.StatusFound, "")
			res.Header.Set("Location", "https://unqualified.invalid/redirect")
			return res, nil
		default:
			t.Fatalf("unqualified target got a request: %s", req.URL)
			return nil, nil
		}
	})}
	session := openSubtitlesFixtureSession(t, `{}`, openSubtitlesAccount, client)
	err := session.Test(t.Context())
	if failure := safeFailure(err); failure == nil || failure.Failure != InvalidResponse || hops != 2 {
		t.Fatalf("test returned %v in %d hops", err, hops)
	}
}
