package activity

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func release(movie, client int32, id string) Grab {
	return Grab{Media: Media{MovieID: movie}, ItemID: id, InfoHash: "HASH-" + id, SourceTitle: "Release.Name", ClientID: client, IndexerID: 1, ClientName: "Client", IndexerName: "Knaben", Quality: "WEBDL-1080p", Origin: "automatic"}
}

func TestOnlyAcknowledgedRemovalBlocklistsItsOwnTitle(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	for _, client := range []int32{1, 2} {
		test.lock(t, client, func(locked *Locked) {
			check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
			check(t, locked.Accepted(ctx, release(client, client, "Same-ID")))
			check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "Same-ID"}}, nil))
		})
	}
	test.lock(t, 1, func(locked *Locked) { check(t, locked.Removed(ctx, []string{"Same-ID", "unlinked"})) })
	test.lock(t, 2, func(locked *Locked) { check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil)) })
	for _, tc := range []struct {
		movie, indexer int32
		title, hash    string
		want           bool
	}{{1, 2, "other", "hash-SAME-ID", true}, {2, 1, "Release.Name", "hash-SAME-ID", false}, {1, 1, "Release.Name", "different", false}, {1, 1, "Release.Name", "", true}, {1, 2, "Release.Name", "", false}, {1, 1, "release.name", "", false}} {
		got, err := test.Blocked(ctx, Media{MovieID: tc.movie}, tc.title, tc.indexer, tc.hash)
		check(t, err)
		if got != tc.want {
			t.Errorf("Blocked(%+v) = %t", tc, got)
		}
	}
	test.count(t, `SELECT count(*) FROM release_blocklist`, 1)
	test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND (movie_id=1 AND data::jsonb @> '{"client_id":1,"origin":"armadarr"}' OR movie_id=2 AND data::jsonb @> '{"client_id":2,"origin":"external"}')`, 2)
	links, err := test.Reservations(ctx)
	check(t, err)
	if len(links) != 0 || test.Present(1, "Same-ID") || test.Present(2, "Same-ID") {
		t.Fatalf("released links = %+v", links)
	}
}

func TestRestartHoldsOnlyMissingLinksUntilDecision(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	coverage := Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}
	pack := Item{ID: "pack", Name: "Show.Season", Category: "tv"}
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{pack}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{Media: coverage}, nil
		}))
		check(t, locked.Accepted(ctx, release(1, 1, "movie")))
		check(t, locked.Accepted(ctx, release(2, 1, "survives")))
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{pack, {ID: "movie"}, {ID: "survives"}}, func(context.Context, Item, bool, bool) (Identification, error) {
			return Identification{Media: coverage}, nil
		}))
	})
	live := []Item{{ID: "survives", Name: "renamed", Category: "other"}}
	for range 2 {
		test.Store = NewStore(test.pool)
		test.lock(t, 1, func(locked *Locked) {
			if err := locked.ResolveRemoval(ctx, testSession, pack.ID, true); !errors.Is(err, ErrConflict) {
				t.Fatalf("before fresh poll: %v", err)
			}
			check(t, locked.Reconcile(ctx, testSession, "films", "tv", live, nil))
			check(t, locked.Reconcile(ctx, testSession, "films", "tv", live, nil))
			links, err := test.Reservations(ctx)
			check(t, err)
			if len(links) != 3 || !links[0].Pending || !links[1].Pending || links[2].Pending || !slices.Equal(links[1].EpisodeIDs, []int32{2, 3}) {
				t.Fatalf("wrong pending split: %+v", links)
			}
			test.count(t, `SELECT count(*) FROM issues WHERE reason IN ('pending_removal','pending_removal_with_episodes')`, 2)
			test.count(t, `SELECT count(*) FROM release_blocklist`, 0)
			test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
		})
	}
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.ResolveRemoval(ctx, testSession, "movie", false))
		check(t, locked.ResolveRemoval(ctx, testSession, pack.ID, true))
		if err := locked.ResolveRemoval(ctx, testSession, "movie", true); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale decision: %v", err)
		}
		test.count(t, `SELECT count(*) FROM release_blocklist WHERE series_id=1 AND info_hash='pack'`, 1)
		test.count(t, `SELECT count(*) FROM history WHERE event='grabbed' AND series_id=1`, 0)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 3)
		test.count(t, `SELECT count(*) FROM issues`, 0)
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 1 || links[0].ItemID != "survives" {
			t.Fatalf("surviving link = %+v", links)
		}
	})
}

func TestOnlyImportsFromThisDownloadReleaseItsCoverage(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		grab := release(0, 1, "pack")
		grab.Media = Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}
		check(t, locked.Accepted(ctx, grab))
		_, err := test.pool.Exec(ctx, `INSERT INTO history(occurred_at,event,series_id,episode_id,source_title,download_id,data) VALUES(now(),'imported',1,2,'file','pack','{"client_id":1}'),(now(),'imported',1,3,'file','pack','{"client_id":2}'),(now()-interval '1 day','imported',1,3,'old torrent','pack','{"client_id":1}')`)
		check(t, err)
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 1 || !slices.Equal(links[0].EpisodeIDs, []int32{3}) {
			t.Fatalf("unimported episodes = %+v", links)
		}
		check(t, locked.Removed(ctx, []string{"pack"}))
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND episode_id=3`, 1)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND episode_id=2`, 0)
		test.count(t, `SELECT count(*) FROM release_blocklist`, 1)
	})
}

func TestImportedSeedingStillPresentButNotReservedOrFailed(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		check(t, locked.Accepted(ctx, release(1, 1, "seeder")))
		_, err := test.pool.Exec(ctx, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES(1,'/old',1000,now(),'DVD',1,now())`)
		check(t, err)
		links, err := test.Reservations(ctx)
		check(t, err)
		if len(links) != 1 {
			t.Fatal("old file treated as completed import")
		}
		_, err = test.pool.Exec(ctx, `INSERT INTO history(occurred_at,event,movie_id,source_title,download_id,data) VALUES(now(),'imported',1,'file','seeder','{"client_id":1}')`)
		check(t, err)
		links, err = test.Reservations(ctx)
		check(t, err)
		if len(links) != 0 || !locked.Present("seeder") {
			t.Fatalf("seeding coverage: %+v", links)
		}
		links, err = test.Links(ctx, 1)
		check(t, err)
		if len(links) != 1 || !links[0].Imported {
			t.Fatal("import status absent from queue link")
		}
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
		test.count(t, `SELECT count(*) FROM media_files`, 1)
	})
}

func TestAbsentPreviouslyDeletedEpisodeCannotStrandTheRestOfAPack(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		grab := release(0, 1, "pack")
		grab.Media = Media{SeriesID: 1, EpisodeIDs: []int32{1, 2}}
		check(t, locked.Accepted(ctx, grab))
		_, err := test.pool.Exec(ctx, `DELETE FROM episodes WHERE id=2`)
		check(t, err)
		reserved, err := test.Reservations(ctx)
		check(t, err)
		if len(reserved) != 1 || !slices.Equal(reserved[0].EpisodeIDs, []int32{1}) {
			t.Fatalf("surviving coverage = %+v", reserved)
		}
		check(t, locked.Removed(ctx, []string{grab.ItemID}))
		reserved, err = test.Reservations(ctx)
		check(t, err)
		if len(reserved) != 0 {
			t.Fatalf("removed pack still reserves coverage: %+v", reserved)
		}
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND episode_id=1`, 1)
		test.count(t, `SELECT count(*) FROM release_blocklist`, 1)
	})
}

func TestDeleteAcknowledgementCannotBlocklistUnobservedItemAfterRestart(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		check(t, locked.Accepted(ctx, release(1, 1, "gone")))
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "gone"}}, nil))
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Removed(ctx, []string{"gone"}))
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		test.count(t, `SELECT count(*) FROM release_blocklist`, 0)
		test.count(t, `SELECT count(*) FROM issues WHERE reason='pending_removal'`, 1)
	})
}

func TestStorageFailureCannotTurnAnAcknowledgedDeleteIntoAnExternalRemoval(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		check(t, locked.Accepted(ctx, release(1, 1, "gone")))
		check(t, locked.Accepted(ctx, release(2, 1, "unrelated")))
		_, err := test.pool.Exec(ctx, `ALTER TABLE history ADD CONSTRAINT refuse_failure CHECK(event<>'download_failed')`)
		check(t, err)
		if err := locked.Removed(ctx, []string{"gone"}); err == nil {
			t.Fatal("missing storage failure")
		}
		test.count(t, `SELECT count(*) FROM release_blocklist`, 0)
		_, err = test.pool.Exec(ctx, `ALTER TABLE history DROP CONSTRAINT refuse_failure`)
		check(t, err)
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		test.count(t, `SELECT count(*) FROM release_blocklist WHERE movie_id=1`, 1)
		test.count(t, `SELECT count(*) FROM release_blocklist WHERE movie_id=2`, 0)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND movie_id=1 AND data::jsonb->>'origin'='armadarr'`, 1)
	})
}

func TestRemovalRechecksImportsAtCommitNotBeforeIdentification(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		check(t, locked.Accepted(ctx, release(1, 1, "done")))
		i := Item{ID: "other", Category: "films"}
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{i}, func(context.Context, Item, bool, bool) (Identification, error) {
			_, err := test.pool.Exec(ctx, `INSERT INTO history(occurred_at,event,movie_id,source_title,download_id,data) VALUES(now(),'imported',1,'file','done','{"client_id":1}')`)
			return Identification{}, err
		}))
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
	})
}

func TestStalledRemovalKeepsItsReasonAcrossStorageRetryAndManualStaysUnchanged(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		check(t, locked.Accepted(ctx, release(1, 1, "stalled")))
		check(t, locked.Accepted(ctx, release(2, 1, "manual")))
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", []Item{{ID: "stalled"}, {ID: "manual"}}, nil))
		_, err := test.pool.Exec(ctx, `ALTER TABLE history ADD CONSTRAINT refuse_failure CHECK(event<>'download_failed')`)
		check(t, err)
		if err := locked.RemovedStalled(ctx, []string{"stalled"}); err == nil {
			t.Fatal("missing storage failure")
		}
		_, err = test.pool.Exec(ctx, `ALTER TABLE history DROP CONSTRAINT refuse_failure`)
		check(t, err)
		check(t, locked.Removed(ctx, []string{"manual"}))
		check(t, locked.Reconcile(ctx, testSession, "films", "tv", nil, nil))
		test.count(t, `SELECT count(*) FROM release_blocklist WHERE movie_id=1 AND message='Removed stalled download'`, 1)
		test.count(t, `SELECT count(*) FROM release_blocklist WHERE movie_id=2 AND message='Removed by operator'`, 1)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND movie_id=1 AND data::jsonb @> '{"origin":"stall_cleanup","blocklisted":true}'`, 1)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND movie_id=2 AND data::jsonb @> '{"origin":"armadarr","blocklisted":true}'`, 1)
	})
}
