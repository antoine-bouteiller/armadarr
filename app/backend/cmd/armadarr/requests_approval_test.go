package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
)

func TestRequestApprovalTriggerSeesCommittedDecision(t *testing.T) {
	const libraryID int32 = 483
	for _, test := range []struct {
		name        string
		key         requests.TitleKey
		seasons     []int32
		wantSeasons []int32
		manual      bool
		admin       bool
	}{
		{name: "manual approval", key: requests.TitleKey{Kind: library.MediaSeries, TMDBID: 100088}, seasons: []int32{2}, wantSeasons: []int32{2}, manual: true},
		{name: "admin submission", key: requests.TitleKey{Kind: library.MediaMovie, TMDBID: 696506}, admin: true},
		{name: "auto-approved user submission", key: requests.TitleKey{Kind: library.MediaSeries, TMDBID: 100088}, seasons: []int32{2, 1, 2}, wantSeasons: []int32{1, 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			adder := requestAddFunc(func(context.Context, library.AddRequest) (int32, error) { return libraryID, nil })
			var fixture *requestFixture
			var calls int
			fixture = newRequestFixtureWithApproval(t, nil, nil, adder, func(kind library.MediaKind, id int32, seasons []int32) {
				calls++
				if kind != test.key.Kind || id != libraryID || !slices.Equal(seasons, test.wantSeasons) {
					t.Errorf("trigger payload = (%s, %d, %v), want (%s, %d, %v)", kind, id, seasons, test.key.Kind, libraryID, test.wantSeasons)
				}
				var status string
				var storedSeasons []int32
				err := fixture.row(`SELECT status, ARRAY(SELECT season_number FROM media_request_seasons WHERE media_request_id = r.id ORDER BY season_number)
					FROM media_requests r WHERE tmdb_id = $1`, test.key.TMDBID).Scan(&status, &storedSeasons)
				if err != nil || status != "approved" || !slices.Equal(storedSeasons, test.wantSeasons) {
					t.Errorf("at trigger: stored status = %q, seasons = %v, err = %v; want committed approval with seasons %v", status, storedSeasons, err, test.wantSeasons)
				}
			})
			fixture.placementDefaults()
			caller := requests.Caller{Login: anaLogin}
			if test.admin {
				caller = requests.Caller{Login: bobLogin, Admin: true}
			} else if !test.manual {
				if err := fixture.domain.UpdateDefaults(ctx, requests.Defaults{AutoApprove: true}); err != nil {
					t.Fatal(err)
				}
			}
			item, err := fixture.domain.Create(ctx, caller, test.key, test.seasons, requests.Placement{})
			if err != nil {
				t.Fatal(err)
			}
			if test.manual {
				if item.Status != requests.Pending || calls != 0 {
					t.Fatalf("pending submission: status = %s, trigger calls = %d", item.Status, calls)
				}
				if err := fixture.domain.Approve(ctx, item.ID, bobLogin, requests.Placement{}); err != nil {
					t.Fatal(err)
				}
				if err := fixture.domain.Approve(ctx, item.ID, bobLogin, requests.Placement{}); !errors.Is(err, library.ErrFailedPrecondition) {
					t.Fatalf("reapproval error = %v, want failed precondition", err)
				}
			}
			if calls != 1 {
				t.Fatalf("trigger calls = %d, want 1", calls)
			}
		})
	}
}

func TestRequestApprovalTriggerSkipsFailures(t *testing.T) {
	for _, name := range []string{"manual approval", "admin submission"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			addFailure := errors.New("library add failed")
			addErr := addFailure
			adder := requestAddFunc(func(context.Context, library.AddRequest) (int32, error) { return 483, addErr })
			var calls int
			fixture := newRequestFixtureWithApproval(t, nil, nil, adder, func(library.MediaKind, int32, []int32) { calls++ })
			fixture.placementDefaults()
			fixture.sql(`CREATE FUNCTION reject_approval() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RAISE EXCEPTION USING ERRCODE = 'A0001', MESSAGE = 'test commit rejection'; END;
			$$`)
			fixture.sql(`CREATE CONSTRAINT TRIGGER reject_approval AFTER INSERT OR UPDATE ON media_requests
				DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.status = 'approved') EXECUTE FUNCTION reject_approval()`)

			key := requests.TitleKey{Kind: library.MediaMovie, TMDBID: 696506}
			attempt := func() error {
				_, err := fixture.domain.Create(ctx, requests.Caller{Login: bobLogin, Admin: true}, key, nil, requests.Placement{})
				return err
			}
			if name == "manual approval" {
				item, err := fixture.domain.Create(ctx, requests.Caller{Login: anaLogin}, key, nil, requests.Placement{})
				if err != nil {
					t.Fatal(err)
				}
				attempt = func() error { return fixture.domain.Approve(ctx, item.ID, bobLogin, requests.Placement{}) }
			}
			if err := attempt(); !errors.Is(err, addFailure) || calls != 0 {
				t.Fatalf("failed Add: err = %v, trigger calls = %d; want Add failure and no trigger", err, calls)
			}
			addErr = nil
			err := attempt()
			var rejected interface{ SQLState() string }
			if !errors.As(err, &rejected) || rejected.SQLState() != "A0001" || calls != 0 {
				t.Fatalf("failed commit: err = %v, trigger calls = %d; want deferred constraint failure and no trigger", err, calls)
			}
		})
	}
}
