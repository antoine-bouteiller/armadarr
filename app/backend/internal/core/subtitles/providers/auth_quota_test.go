package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestRequiredAuthRecordsSeparatelyWithoutDoubleCountingHealth(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
	var failAuth, failInfo bool
	var saved Credentials
	credential := Credentials{APIKey: "fixture-api-key", Username: "fixture-user", Password: "fixture-password"}
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_ json.RawMessage, raw json.RawMessage, client *http.Client) (Session, error) {
		if err := json.Unmarshal(raw, &saved); err != nil {
			return nil, err
		}
		return fixtureSession{test: func(ctx context.Context) error {
			err := WithAuth(ctx, func(ctx context.Context) error {
				if err := request(ctx, client, "login"); err != nil {
					return err
				}
				if failAuth {
					return &Error{Failure: Unauthorized, Err: fmt.Errorf("response includes %s", credential.Password)}
				}
				return nil
			})
			if err != nil {
				return err
			}
			if err := request(ctx, client, "infos/user"); err != nil {
				return err
			}
			if failInfo {
				return &Error{Failure: InvalidResponse}
			}
			return nil
		}}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	account := updateAccount(t, domain, OpenSubtitlesCom, Change{Enabled: new(true), Credentials: &credential})
	failAuth = true
	outcome, err := domain.Test(ctx, account.ID)
	must(t, err)
	if !outcome.Attempted || outcome.Failure != Unauthorized || len(issueList(t, pool)) != 0 {
		t.Fatalf("failed login counted more than once: %+v", outcome)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"auth:unauthorized", "test:unauthorized"}) {
		t.Fatalf("failed login rows = %v", got)
	}
	_, err = domain.Update(ctx, account.ID, Change{Settings: &Settings{UseHash: false}})
	must(t, err)
	failAuth, failInfo = false, true
	outcome, err = domain.Test(ctx, account.ID)
	must(t, err)
	if !outcome.Attempted || outcome.Failure != InvalidResponse || len(issueList(t, pool)) != 1 || saved != credential {
		t.Fatalf("successful login wiped the failure streak or did not use saved credentials: %+v", outcome)
	}
	failInfo = false
	outcome, err = domain.Test(ctx, account.ID)
	must(t, err)
	if !outcome.Attempted || outcome.Failure != "" || len(issueList(t, pool)) != 0 {
		t.Fatalf("successful test did not clear account: %+v", outcome)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"auth:unauthorized", "test:unauthorized", "auth:", "test:invalid_response", "auth:", "test:"}) {
		t.Fatalf("test/auth rows = %v", got)
	}
	var all string
	must(t, pool.QueryRow(ctx, `SELECT json_agg(c)::text FROM subtitle_provider_calls c`).Scan(&all))
	public, err := json.Marshal(outcome)
	must(t, err)
	for _, secret := range []string{credential.APIKey, credential.Username, credential.Password} {
		if bytes.Contains(append(public, all...), []byte(secret)) {
			t.Fatal("test diagnostics contain credentials")
		}
	}
}

func TestQuotaSignalsDoNotInventDeadlinesAndLastAllowanceCompletes(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx := t.Context()
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
	now := time.Now()
	resetAt := now.Add(time.Hour)
	var downloads int
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, _ Query) ([]Candidate, error) {
				return []Candidate{{ID: "file", Language: "en"}}, request(ctx, client, "search")
			},
			test: func(ctx context.Context) error {
				if err := request(ctx, client, "infos/user"); err != nil {
					return err
				}
				return &Error{Failure: Unauthorized}
			},
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				if err := request(ctx, client, "download-api"); err != nil {
					return nil, err
				}
				downloads++
				switch downloads {
				case 1:
					return nil, &Error{Failure: InvalidResponse, Err: errors.New("unqualified 406")}
				case 2:
					return nil, &Error{Failure: QuotaExceeded}
				case 3:
					SetQuotaDeadline(ctx, resetAt)
				case 5:
					return nil, &Error{Failure: QuotaExceeded, QuotaReset: resetAt.Add(time.Hour)}
				}
				return []byte(validSRT), request(ctx, client, "content")
			},
		}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	domain.now = func() time.Time { return now }
	account := enableAccount(t, domain, OpenSubtitlesCom, false)
	candidates, err := domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(candidates) != 1 {
		t.Fatal("missing fixture candidate")
	}
	candidate := candidates[0]
	_, err = domain.Test(ctx, account.ID) // first health-eligible failure
	must(t, err)
	for _, category := range []Failure{InvalidResponse, QuotaExceeded} {
		_, attempted, err := domain.Download(ctx, candidate)
		var site *Error
		if !attempted || !errors.As(err, &site) || site.Failure != category || site.Err != nil {
			t.Fatalf("download: attempted=%t error=%v want %v", attempted, err, category)
		}
		if issues := issueList(t, pool); len(issues) != 1 || issues[0].Params["failure"] != "invalid_response" {
			t.Fatalf("quota should neither clear nor replace the open health issue: %+v", issues)
		}
	}
	body, attempted, err := domain.Download(ctx, candidate)
	must(t, err)
	if !attempted || string(body) != validSRT || len(issueList(t, pool)) != 0 {
		t.Fatalf("last allowance was not a success: attempted=%t, body length=%d", attempted, len(body))
	}
	now = resetAt.Add(-time.Second)
	interactive := movieWant
	interactive.Interactive = true
	for _, search := range []Query{movieWant, interactive} {
		got, err := domain.Candidates(ctx, search)
		must(t, err)
		if len(got) != 0 {
			t.Fatal("quota allowed a search before reset")
		}
	}
	if _, attempted, err := domain.Download(ctx, candidate); attempted || err != nil {
		t.Fatalf("quota allowed a download before reset: %t, %v", attempted, err)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"automatic_search:", "test:unauthorized", "download:invalid_response", "download:quota_exceeded", "download:"}) {
		t.Fatalf("quota skips left call rows: %v", got)
	}
	now = resetAt
	if _, attempted, err := domain.Download(ctx, candidate); !attempted || err != nil {
		t.Fatalf("at reset: attempted=%t error=%v", attempted, err)
	}
	if _, attempted, err := domain.Download(ctx, candidate); !attempted || err == nil {
		t.Fatalf("qualified refusal: attempted=%t error=%v", attempted, err)
	}
	if _, attempted, err := domain.Download(ctx, candidate); attempted || err != nil {
		t.Fatalf("qualified refusal did not protect next admission: attempted=%t error=%v", attempted, err)
	}
	restarted := New(store, []Driver{driver}, Clients{Direct: client})
	restarted.now = domain.now
	if _, attempted, err := restarted.Download(ctx, candidate); !attempted || err != nil {
		t.Fatalf("quota survived restart: attempted=%t error=%v", attempted, err)
	}
}

func TestQualifiedQuotaOrdersConcurrentAdmissionWithoutBarringAnotherAccount(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	startedContent := make(chan struct{})
	releaseContent := make(chan struct{})
	searchedOther := make(chan struct{}, 2)
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/signed-a":
			close(startedContent)
			select {
			case <-releaseContent:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		case "/search-b":
			searchedOther <- struct{}{}
		}
		return response(req), nil
	})}
	deadline := time.Now().Add(time.Hour)
	limitedDriver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, _ Query) ([]Candidate, error) {
				return []Candidate{{ID: "same-file", Language: "en"}}, request(ctx, client, "search-a")
			},
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				if err := request(ctx, client, "download-api"); err != nil {
					return nil, err
				}
				SetQuotaDeadline(ctx, deadline)
				return []byte(validSRT), request(ctx, client, "signed-a")
			},
		}, nil
	}}
	otherDriver := fixtureDriver{kind: Gestdown, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, _ Query) ([]Candidate, error) {
				return []Candidate{{ID: "same-file", Language: "en"}}, request(ctx, client, "search-b")
			},
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				return []byte(validSRT), request(ctx, client, "signed-b")
			},
		}, nil
	}}
	domain := New(store, []Driver{limitedDriver, otherDriver}, Clients{Direct: client})
	limited := enableAccount(t, domain, OpenSubtitlesCom, false)
	other := enableAccount(t, domain, Gestdown, false)
	want := Query{MediaKind: Episode, TVDBID: 42, IMDbID: "tt0133093", Episode: 1, Language: "en"}
	first, err := domain.Candidates(ctx, want)
	must(t, err)
	<-searchedOther
	if len(first) != 2 || first[0].ProviderID != limited.ID {
		t.Fatalf("initial alternatives = %v", first)
	}
	delivery := make(chan error, 1)
	go func() {
		body, attempted, err := domain.Download(ctx, first[0])
		if err == nil && (!attempted || string(body) != validSRT) {
			err = errors.New("the final allowance did not complete")
		}
		delivery <- err
	}()
	select {
	case <-startedContent:
	case <-ctx.Done():
		t.Fatal("last-allowance content hop never began")
	}
	type searchResult struct {
		candidates []Candidate
		err        error
	}
	searchDone := make(chan searchResult, 1)
	go func() {
		candidates, err := domain.Candidates(ctx, want)
		searchDone <- searchResult{candidates, err}
	}()
	select {
	case <-searchedOther:
	case <-ctx.Done():
		t.Fatal("independent account search was blocked by the first account's download")
	}
	close(releaseContent)
	must(t, <-delivery)
	searched := <-searchDone
	must(t, searched.err)
	if len(searched.candidates) != 1 || searched.candidates[0].ProviderID != other.ID {
		t.Fatalf("admitted the exhausted account or lost the other account: %v", searched.candidates)
	}
	if _, attempted, err := domain.Download(ctx, first[0]); attempted || err != nil {
		t.Fatalf("exhausted candidate: attempted=%t err=%v", attempted, err)
	}
	if _, attempted, err := domain.Download(ctx, first[1]); !attempted || err != nil {
		t.Fatalf("second account was barred from the same ID: attempted=%t err=%v", attempted, err)
	}
	listed, err := domain.List(ctx)
	must(t, err)
	if !listed[0].QuotaUntil.Equal(deadline) || !listed[1].QuotaUntil.IsZero() {
		t.Fatalf("quota deadlines = %v, %v", listed[0].QuotaUntil, listed[1].QuotaUntil)
	}
	if got := callResults(t, pool, limited.ID); !slices.Equal(got, []string{"automatic_search:", "download:"}) {
		t.Fatalf("limited account records = %v", got)
	}
}
