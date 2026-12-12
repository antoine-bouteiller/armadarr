package activity

import (
	"context"
	"slices"
	"testing"
)

func TestPollRetainsKnownAliasWithoutInventingAttribution(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	const key = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const alias = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	item := Item{ID: key, Name: "Movie.2023", Category: "manual", AlternateID: alias}
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, nil))
		// A later complete observation still contains this same queue key, but not the optional hash fields.
		item.AlternateID = ""
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, nil))
		if !locked.Present(alias) {
			t.Fatal("lost the second hash of a continuously present unmanaged torrent")
		}
		test.count(t, `SELECT count(*) FROM activity_links`, 0)
		// The category change now supplies an independent catalog match.
		item.Category = "films"
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{Media: Media{MovieID: 1}}, nil
		}))
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{Media: Media{MovieID: 1}}, nil
		}))
		if !locked.Present(alias) {
			t.Fatal("restart lost a persisted link alias")
		}
		check(t, locked.Removed(ctx, []string{key}))
	})
	blocked, err := test.Blocked(ctx, Media{MovieID: 1}, "A different listing", 0, alias)
	if err != nil || !blocked || test.Present(1, alias) {
		t.Fatalf("removed alias: blocked=%v err=%v present=%v", blocked, err, test.Present(1, alias))
	}
	test.count(t, `SELECT count(*) FROM history WHERE event='grabbed'`, 0)
}

func TestPollRekeysHybridGrabAndRetainsImports(t *testing.T) {
	for _, scenario := range []string{"running", "pending after restart"} {
		t.Run(scenario, func(t *testing.T) {
			test := setup(t)
			ctx := t.Context()
			test.lock(t, 1, func(locked *Locked) {
				check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
				grab := release(0, 1, "v1")
				grab.Media = Media{SeriesID: 1, EpisodeIDs: []int32{1, 2}}
				check(t, locked.Accepted(ctx, grab))
				check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "v1"}}, nil))
				_, err := test.pool.Exec(ctx, `INSERT INTO history(occurred_at,event,series_id,episode_id,source_title,download_id,data) VALUES(now(),'imported',1,1,'file','v1','{"client_id":1}')`)
				check(t, err)
			})
			if scenario == "pending after restart" {
				test.Store = NewStore(test.pool)
				test.lock(t, 1, func(locked *Locked) {
					check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
				})
				test.count(t, `SELECT count(*) FROM issues WHERE subject='v1' AND reason='pending_removal_with_episodes'`, 1)
			}
			test.lock(t, 1, func(locked *Locked) {
				for range 2 {
					check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "v2", AlternateID: "v1", Category: "tv"}}, nil))
				}
				links, err := test.Reservations(ctx)
				check(t, err)
				if len(links) != 1 || links[0].ItemID != "v2" || links[0].AlternateID != "v1" || links[0].Origin != "grabbed" || links[0].Pending || !slices.Equal(links[0].EpisodeIDs, []int32{2}) {
					t.Fatalf("rekeyed reservation = %+v", links)
				}
				if !locked.Present("v1") || !locked.Present("v2") {
					t.Fatal("rekey lost canonical presence or alias")
				}
			})
			test.count(t, `SELECT count(*) FROM issues WHERE reason='pending_removal_with_episodes'`, 0)
			test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
		})
	}
}
