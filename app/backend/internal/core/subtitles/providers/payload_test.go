package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestDownloadChecksDecodedUTF8AndInclusiveSize(t *testing.T) {
	store, _, _ := openStore(t)
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) { return response(req), nil })}
	var payload []byte
	var decodeErr error
	driver := fixtureDriver{kind: Gestdown, open: func(_, _ json.RawMessage, client *http.Client) (Session, error) {
		return fixtureSession{download: func(ctx context.Context, _ Candidate) ([]byte, error) {
			if err := request(ctx, client, "content"); err != nil {
				return nil, err
			}
			return payload, decodeErr
		}}, nil
	}}
	domain := New(store, []Driver{driver}, Clients{Direct: client})
	account := createAccount(t, domain, Gestdown, "Shows", 1, false)
	candidate := Candidate{ProviderID: account.ID, Kind: Gestdown, ID: "file"}
	prefix := []byte("1\n00:00:01,000 --> 00:00:02,000\n")
	const limit = 2 * 1024 * 1024
	boundary := bytes.Clone(prefix)
	boundary = append(boundary, bytes.Repeat([]byte("x"), limit-len(prefix)-1)...)
	boundary = append(boundary, '\n')
	for _, tc := range []struct {
		name   string
		body   []byte
		err    error
		accept bool
	}{
		{name: "UTF8 at limit", body: boundary, accept: true},
		{name: "one byte over", body: append(bytes.Clone(boundary), '\n')},
		{name: "invalid UTF8 in complete cue", body: append(bytes.Clone(prefix), 0xff, '\n')},
		{name: "empty document"},
		{name: "HTML response", body: []byte("<html>gateway</html>")},
		{name: "driver rejected on-wire body", err: &PayloadError{Err: errors.New("protected content URL")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, decodeErr = tc.body, tc.err
			body, attempted, err := domain.Download(t.Context(), candidate)
			if !attempted {
				t.Fatal("the outbound content request was not counted")
			}
			if tc.accept {
				if err != nil || !bytes.Equal(body, payload) {
					t.Fatalf("valid subtitle changed or rejected: length=%d err=%v", len(body), err)
				}
				return
			}
			var site *Error
			if len(body) != 0 || !errors.As(err, &site) || site.Failure != InvalidResponse || site.Err != nil {
				t.Fatalf("invalid subtitle not safely rejected: length=%d err=%v", len(body), err)
			}
		})
	}
}
