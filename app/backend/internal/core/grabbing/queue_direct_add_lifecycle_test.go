package grabbing

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

func TestDirectQueueAddFencesSequentialGrabUntilPoll(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response error
		fenced   bool
	}{
		{name: "accepted", fenced: true},
		{name: "duplicate response", response: &downloadclients.Error{Reason: downloadclients.Rejected, Err: downloadclients.ErrUnconfirmedAdd}, fenced: true},
		{name: "definite refusal", response: &downloadclients.Error{Reason: downloadclients.Rejected, Err: errors.New("torrent refused")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			pool := submissionCatalog(t)
			clients := downloadclients.NewStore(pool, nil)
			client, err := clients.Create(ctx, downloadclients.Client{
				Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true, Settings: json.RawMessage(`{}`),
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			release := submissionHashRelease(arrivalTitle, "c")
			session := &directAddLifecycleSession{firstResponse: tc.response, observedID: release.InfoHash}
			tracker := activity.NewStore(pool)
			source := new(listingFixture)
			queue := downloadclients.NewQueue(clients, []downloadclients.Driver{session}, nil)
			domain := New(pool, source, clients, queue, tracker)
			queue.SetActivity(tracker, domain.IdentifyPoll)
			runSubmissionQueue(t, queue, 1)

			// Queue.Add is the ordinary Downloads AddDownload path, not a Grab.
			if err := queue.Add(ctx, client.ID, downloadclients.Addition{Magnet: release.Magnet}); !errors.Is(err, tc.response) {
				t.Fatalf("direct add = %v; want %v", err, tc.response)
			}
			var grabbed int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE event='grabbed'`).Scan(&grabbed); err != nil || grabbed != 0 {
				t.Fatalf("direct add fabricated grab history: rows=%d, err=%v", grabbed, err)
			}
			wantID, wantErr, wantAdds, wantFetches := "", ErrUnavailable, int32(1), 0
			if !tc.fenced {
				wantID, wantErr, wantAdds, wantFetches = release.InfoHash, nil, 2, 1
			}
			id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, release, nil, nil)
			if !errors.Is(err, wantErr) || id != wantID || session.adds.Load() != wantAdds || source.fetches != wantFetches {
				t.Fatalf("grab after direct add before repoll: id=%q, err=%v, adds=%d, fetches=%d", id, err, session.adds.Load(), source.fetches)
			}
			if tc.fenced {
				wait, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				_, events := queue.Subscribe(wait)
				for !tracker.Present(client.ID, release.InfoHash) {
					select {
					case <-events:
					case <-wait.Done():
						t.Fatal("client did not successfully poll after direct add")
					}
				}
				other := submissionHashRelease(arrivalTitle, "d")
				id, _, err := domain.SubmitManual(ctx, Target{MovieID: 1}, other, nil, nil)
				if err != nil || id != other.InfoHash || session.adds.Load() != 2 || source.fetches != 1 {
					t.Fatalf("grab after poll = %q, %v, adds=%d, fetches=%d", id, err, session.adds.Load(), source.fetches)
				}
			}
		})
	}
}

type directAddLifecycleSession struct {
	downloadclients.Session
	firstResponse error
	observedID    string
	present       atomic.Bool
	adds          atomic.Int32
}

func (*directAddLifecycleSession) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }

func (s *directAddLifecycleSession) Open(_, _ json.RawMessage) (downloadclients.Session, error) {
	return s, nil
}

func (s *directAddLifecycleSession) Poll(context.Context) ([]downloadclients.Item, error) {
	if s.present.Load() {
		return []downloadclients.Item{{ID: s.observedID}}, nil
	}
	return nil, nil
}

func (s *directAddLifecycleSession) Add(context.Context, downloadclients.Addition) error {
	if s.adds.Add(1) == 1 && s.firstResponse != nil {
		if errors.Is(s.firstResponse, downloadclients.ErrUnconfirmedAdd) {
			s.present.Store(true)
		}
		return s.firstResponse
	}
	s.present.Store(true)
	return nil
}
