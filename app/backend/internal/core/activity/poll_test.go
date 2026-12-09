package activity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestIssueReportFailureDoesNotUndoFirstObservation(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		_, err := test.pool.Exec(ctx, "ALTER TABLE issues RENAME TO unavailable_issues")
		check(t, err)
		item := Item{ID: "observed", Category: "films"}
		err = locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{Media: Media{MovieID: 1}}, nil
		})
		if err != nil {
			t.Errorf("committed poll returned %v", err)
		}
		_, err = test.pool.Exec(ctx, "ALTER TABLE unavailable_issues RENAME TO issues")
		check(t, err)
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		test.count(t, "SELECT count(*) FROM activity_links", 0)
		test.count(t, "SELECT count(*) FROM history WHERE event='download_failed' AND data::jsonb->>'origin'='external'", 1)
	})
}

var otherSession = uuid.New()

func TestPollReservesOnlyCompleteInCategoryMatches(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	items := []Item{{ID: "a", Name: "Movie.2023", Category: "shared"}, {ID: "b", Name: "Show.S01E02E03", Category: "shared"}, {ID: "c", Name: "Private", Category: "manual"}, {ID: "d", Name: "Unknown"}, {ID: "e", Name: "Not in library", Category: "shared"}}
	identify := func(_ context.Context, item Item, movie, series bool) (Identification, error) {
		if !movie || !series {
			t.Fatal("shared category must consider both media kinds")
		}
		switch item.ID {
		case "a":
			return Identification{Media: Media{MovieID: 1}}, nil
		case "b":
			return Identification{Media: Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}}, nil
		case "e":
			return Identification{}, nil
		default:
			t.Fatalf("unexpected identification for %series", item.ID)
			return Identification{}, nil
		}
	}
	for range 2 {
		test.Store = NewStore(test.pool)
		test.lock(t, 1, func(locked *Locked) {
			if locked.Ready(testSession) {
				t.Fatal("may add before first successful poll")
			}
			check(t, locked.Reconcile(ctx, testSession, "shared", "shared", items, identify))
			if !locked.Ready(testSession) || locked.Ready(otherSession) {
				t.Fatal("readiness did not match the polled session")
			}
			links, err := test.Reservations(ctx)
			check(t, err)
			if len(links) != 2 || links[0].MovieID != 1 || !slices.Equal(links[1].EpisodeIDs, []int32{2, 3}) {
				t.Fatalf("reservations = %+v", links)
			}
			for _, item := range items {
				if !locked.Present(item.ID) {
					t.Fatalf("missing presence for %series", item.ID)
				}
			}
			test.count(t, `SELECT count(*) FROM issues`, 0)
			test.count(t, `SELECT count(*) FROM history`, 0)
		})
	}
}

func TestAmbiguousConfirmationSurvivesRenamesAndDismissal(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "same-ID", Name: "Ambiguous.Show", Category: "tv"}
	match := func(context.Context, Item, bool, bool) (Identification, error) {
		return Identification{Ambiguous: true}, nil
	}
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "movies", "tv", []Item{item}, match))
		issues := tasks.NewStore(test.pool)
		found, err := issues.ListIssues(ctx, false)
		check(t, err)
		if len(found) != 1 || found[0].Scope != "1" || found[0].Subject != item.ID || found[0].Reason != "ambiguous_download" {
			t.Fatalf("issues = %+v", found)
		}
		check(t, issues.DismissIssue(ctx, found[0].ID))
		check(t, locked.Reconcile(ctx, testSession, "movies", "tv", []Item{item}, match))
		test.count(t, `SELECT count(*) FROM issues WHERE dismissed_at IS NULL`, 0)
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 0 {
			t.Fatal("dismissal reserved coverage")
		}
		if locked.Confirm(ctx, testSession, item.ID, Media{SeriesID: 1, EpisodeIDs: []int32{2, 999}}) == nil {
			t.Fatal("accepted a partial correction")
		}
		check(t, locked.Confirm(ctx, testSession, item.ID, Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}))
		test.count(t, `SELECT count(*) FROM issues`, 0)
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		item.Name = "Renamed.Movie"
		item.Category = "other"
		check(t, locked.Reconcile(ctx, testSession, "movies", "tv", []Item{item}, nil))
		links, err := test.Links(ctx, 1)
		check(t, err)
		if len(links) != 1 || links[0].Origin != "operator" || !slices.Equal(links[0].EpisodeIDs, []int32{2, 3}) {
			t.Fatalf("confirmed link lost: %+v", links)
		}
		if locked.Confirm(ctx, testSession, item.ID, Media{MovieID: 1}) == nil {
			t.Fatal("silently replaced operator decision")
		}
		test.count(t, `SELECT count(*) FROM history`, 0)
	})
}

func TestUncertainAddRequiresFreshSuccessfulClientPoll(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		locked.Uncertain()
	})
	test.lock(t, 2, func(locked *Locked) { check(t, locked.Reconcile(ctx, otherSession, "films", "tv", nil, nil)) })
	test.lock(t, 1, func(locked *Locked) {
		if locked.Ready(testSession) {
			t.Fatal("uncertain add did not fence this client")
		}
		item := Item{ID: "candidate", Name: "unknown", Category: "films"}
		err := locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{}, errors.New("http://secret.invalid/?passkey=private")
		})
		if err == nil || strings.Contains(err.Error(), "private") || locked.Ready(testSession) {
			t.Fatalf("barrier or redaction failed: %v", err)
		}
		item.Category = "other"
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, nil))
		if !locked.Ready(testSession) || !locked.Present(item.ID) || test.Present(2, item.ID) {
			t.Fatal("fresh poll lost canonical presence")
		}
		test.count(t, `SELECT count(*) FROM history`, 0)
	})
}

func TestLostOrConflictingAutomaticCoverageRequiresFreshDecision(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	first := Item{ID: "first", Name: "Show.S01E02E03", Category: "tv"}
	second := Item{ID: "second", Name: "different torrent", Category: "tv"}
	test.lock(t, 1, func(locked *Locked) {
		original := Identification{Media: Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}}
		ambiguous := true
		identify := func(_ context.Context, item Item, _, _ bool) (Identification, error) {
			if item.ID == first.ID && !ambiguous {
				return original, nil
			}
			return Identification{Ambiguous: true}, nil
		}
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{first, second}, identify))
		issueID := func() int32 {
			var id int32
			check(t, test.pool.QueryRow(ctx, `SELECT id FROM issues WHERE subject='first' AND reason='ambiguous_download'`).Scan(&id))
			return id
		}
		stale := issueID()
		ambiguous = false
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{first, second}, identify))
		check(t, locked.Confirm(ctx, testSession, second.ID, Media{SeriesID: 1, EpisodeIDs: []int32{2}}))
		both, err := test.Reservations(ctx)
		check(t, err)
		if len(both) != 2 {
			t.Fatal("operator confirmation evicted an overlapping torrent")
		}
		_, err = test.pool.Exec(ctx, `DELETE FROM episodes WHERE id=3`)
		check(t, err)
		ambiguous = true
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{first, second}, identify))
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 1 || links[0].ItemID != second.ID {
			t.Fatalf("stale automatic attribution survived incomplete match: %+v", links)
		}
		test.count(t, `SELECT count(*) FROM issues WHERE subject='first' AND reason='ambiguous_download'`, 1)
		coverage := Media{SeriesID: 1, EpisodeIDs: []int32{2}}
		if err := locked.ConfirmIssue(ctx, testSession, first.ID, stale, coverage); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale ambiguity decision = %v; want conflict", err)
		}
		check(t, locked.ConfirmIssue(ctx, testSession, first.ID, issueID(), coverage))
		test.count(t, `SELECT count(*) FROM history`, 0)
	})
}

func TestAcceptedGrabWaitsForObservationOnlyThroughGracePeriod(t *testing.T) {
	for _, appears := range []bool{true, false} {
		name := "never observed"
		if appears {
			name = "observed then removed"
		}
		t.Run(name, func(t *testing.T) {
			test := setup(t)
			ctx := t.Context()
			test.lock(t, 1, func(locked *Locked) {
				check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
				check(t, locked.Accepted(ctx, release(1, 1, "delayed")))
				for range 2 {
					check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
					reservations, err := test.Reservations(ctx)
					check(t, err)
					if len(reservations) != 1 || reservations[0].Origin != "grabbed" || reservations[0].Pending {
						t.Fatalf("unobserved grab reservation = %+v", reservations)
					}
					test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
				}
				if appears {
					check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "delayed", Category: "films"}}, nil))
					test.count(t, `SELECT count(*) FROM activity_links WHERE origin='grabbed'`, 1)
				} else {
					_, err := test.pool.Exec(ctx, `UPDATE activity_links SET linked_at=now()-interval '3 minutes'`)
					check(t, err)
				}
				check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
				reservations, err := test.Reservations(ctx)
				check(t, err)
				if len(reservations) != 0 {
					t.Fatalf("released grab still reserves coverage: %+v", reservations)
				}
				test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND data::jsonb->>'origin'='external'`, 1)
			})
		})
	}
}
