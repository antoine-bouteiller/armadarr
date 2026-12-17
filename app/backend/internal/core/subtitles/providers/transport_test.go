package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestOnlyOperationContextCanSendRequestsAndFailedOpenIsMisconfigured(t *testing.T) {
	store, pool, _ := openStore(t)
	var sent int
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		sent++
		return response(req), nil
	})}
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		// An accidental request in Open must not escape the domain's attempt accounting.
		return nil, request(t.Context(), client, "illegal-open-request")
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	account := createAccount(t, domain, OpenSubtitlesCom, "Broken", 1, false)
	got, err := domain.Candidates(t.Context(), movieWant)
	must(t, err)
	if sent != 0 || len(got) != 0 || len(callResults(t, pool, account.ID)) != 0 {
		t.Fatalf("session open sent %d requests or had a search outcome", sent)
	}
	if issues := issueList(t, pool); len(issues) != 1 || issues[0].Reason != "subtitle_provider_misconfigured" {
		t.Fatalf("failed session open issue = %+v", issues)
	}
	must(t, domain.Delete(t.Context(), account.ID))
	if len(issueList(t, pool)) != 0 {
		t.Fatal("removal did not clear the misconfiguration issue")
	}
}

func TestDriverClientPacesHopsWithinOneLogicalCall(t *testing.T) {
	store, pool, _ := openStore(t)
	var stamps []time.Time
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		stamps = append(stamps, time.Now())
		return response(req), nil
	})}
	const spacing = 35 * time.Millisecond
	driver := fixtureDriver{kind: Gestdown, interval: spacing, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{search: func(ctx context.Context, _ Query) ([]Candidate, error) {
			if err := request(ctx, client, "lookup"); err != nil {
				return nil, err
			}
			return []Candidate{{ID: "file", Language: "en"}}, request(ctx, client, "episode")
		}}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Solving: client})
	account := createAccount(t, domain, Gestdown, "Shows", 1, false)
	got, err := domain.Candidates(t.Context(), Query{MediaKind: Episode, TVDBID: 42, Episode: 1, Language: "en"})
	must(t, err)
	if len(got) != 1 || len(stamps) != 2 || stamps[1].Sub(stamps[0]) < spacing-5*time.Millisecond {
		t.Fatalf("two requests were not paced: %v", stamps)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"automatic_search:"}) {
		t.Fatalf("multi-hop search records = %v", got)
	}
}

func TestCancellationDuringRequestPacingDoesNotSpendAnAttempt(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	enteredDownload := make(chan struct{})
	contentSent := make(chan struct{}, 1)
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/content" {
			contentSent <- struct{}{}
		}
		return response(req), nil
	})}
	driver := fixtureDriver{kind: OpenSubtitlesCom, interval: time.Hour, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			search: func(ctx context.Context, _ Query) ([]Candidate, error) {
				return []Candidate{{ID: "file", Language: "en"}}, request(ctx, client, "search")
			},
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				close(enteredDownload)
				return []byte(validSRT), request(ctx, client, "content")
			},
		}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	account := createAccount(t, domain, OpenSubtitlesCom, "Movies", 1, false)
	candidates, err := domain.Candidates(ctx, movieWant)
	must(t, err)
	if len(candidates) != 1 {
		t.Fatal("missing fixture candidate")
	}
	done := make(chan error, 1)
	var attempted atomic.Bool
	go func() {
		_, sent, err := domain.Download(ctx, candidates[0])
		attempted.Store(sent)
		done <- err
	}()
	select {
	case <-enteredDownload:
	case <-time.After(time.Second):
		t.Fatal("download did not reach the paced client")
	}
	select {
	case <-contentSent:
		t.Fatal("content escaped pacing")
	case <-time.After(25 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || attempted.Load() {
			t.Fatalf("canceled download: attempted=%t err=%v", attempted.Load(), err)
		}
	case <-time.After(time.Second):
		t.Fatal("request pacing did not honor cancellation")
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"automatic_search:"}) {
		t.Fatalf("cancellation before the first request left a row: %v", got)
	}
}

func TestCancellationAfterFirstRequestRecordsCallButDoesNotChangeHealth(t *testing.T) {
	store, pool, _ := openStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	inFlight := make(chan struct{})
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/wait-for-cancel" {
			close(inFlight)
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		return response(req), nil
	})}
	driver := fixtureDriver{kind: OpenSubtitlesCom, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{
			download: func(ctx context.Context, _ Candidate) ([]byte, error) {
				return nil, request(ctx, client, "wait-for-cancel")
			},
			test: func(ctx context.Context) error {
				if err := request(ctx, client, "test"); err != nil {
					return err
				}
				return &Error{Failure: Unauthorized}
			},
		}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	account := createAccount(t, domain, OpenSubtitlesCom, "Movies", 1, false)
	_, err := domain.Test(ctx, account.ID)
	must(t, err)
	done := make(chan error, 1)
	go func() {
		_, attempted, err := domain.Download(ctx, Candidate{ProviderID: account.ID, Kind: account.Kind, ID: "chosen"})
		if !attempted {
			err = errors.New("outbound request not counted")
		}
		done <- err
	}()
	select {
	case <-inFlight:
	case <-ctx.Done():
		t.Fatal("download did not start")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled call: %v", err)
	}
	if got := issueList(t, pool); len(got) != 0 {
		t.Fatalf("caller cancellation advanced the health streak: %v", got)
	}
	_, err = domain.Test(t.Context(), account.ID)
	must(t, err)
	if got := issueList(t, pool); len(got) != 1 || got[0].Reason != "subtitle_provider_failing" {
		t.Fatalf("caller cancellation reset the health streak: %v", got)
	}
	if got := callResults(t, pool, account.ID); !slices.Equal(got, []string{"test:unauthorized", "download:unreachable", "test:unauthorized"}) {
		t.Fatalf("canceled call records = %v", got)
	}
}
