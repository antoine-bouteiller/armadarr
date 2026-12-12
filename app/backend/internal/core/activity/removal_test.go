package activity

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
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

func assertSettledImportCoverage(t *testing.T, locked *Locked, observed Link, want Media, wantSettled bool) {
	t.Helper()
	got, settled, err := locked.SettledImportCoverage(t.Context(), testSession, observed)
	check(t, err)
	matchesMedia := got.MovieID == want.MovieID && got.SeriesID == want.SeriesID && slices.Equal(got.EpisodeIDs, want.EpisodeIDs)
	if settled != wantSettled || (settled && !matchesMedia) {
		t.Fatalf("SettledImportCoverage = (%+v, %t), want (%+v, %t)", got, settled, want, wantSettled)
	}
}

func TestSettledImportCoverage(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, Item{ID: "pack", Category: "tv"}, Media{SeriesID: 1, EpisodeIDs: []int32{1, 2}})
		observed := test.importLink(t)
		check(t, locked.RecordInspection(ctx, testSession, observed, []int32{2, 3, 4}, true))
		credit := func(episode int32) {
			t.Helper()
			check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
				return locked.RecordImport(ctx, tx, testSession, observed, "file.mkv", ImportTarget{SeriesID: 1, EpisodeID: episode})
			}))
		}

		credit(2)
		t.Run("partial credit", func(t *testing.T) { assertSettledImportCoverage(t, locked, observed, Media{}, false) })
		credit(3)
		_, err := test.pool.Exec(ctx, `DELETE FROM episodes WHERE id=4`)
		check(t, err)
		t.Run("live effective coverage", func(t *testing.T) {
			assertSettledImportCoverage(t, locked, observed, Media{SeriesID: 1, EpisodeIDs: []int32{2, 3}}, true)
		})
		t.Run("stale generation", func(t *testing.T) {
			stale := observed
			stale.LinkedAt = observed.LinkedAt.Add(-time.Second)
			assertSettledImportCoverage(t, locked, stale, Media{}, false)
		})
		for _, tc := range []struct {
			name              string
			pending, awaiting bool
		}{
			{name: "pending", pending: true},
			{name: "awaiting observation", awaiting: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := test.pool.Exec(ctx, `UPDATE activity_links SET pending=$1, awaiting_observation=$2 WHERE client_id=1 AND item_id='pack'`, tc.pending, tc.awaiting)
				check(t, err)
				assertSettledImportCoverage(t, locked, observed, Media{}, false)
			})
		}
		_, err = test.pool.Exec(ctx, `UPDATE activity_links SET pending=false, awaiting_observation=false WHERE client_id=1 AND item_id='pack'`)
		check(t, err)
		check(t, locked.ReconcileImportIssues(ctx, testSession, observed, []tasks.Issue{{Subject: "extra.mkv", Reason: ImportMultiEpisode}}))
		t.Run("open issue", func(t *testing.T) { assertSettledImportCoverage(t, locked, observed, Media{}, false) })
		_, err = test.pool.Exec(ctx, `UPDATE issues SET dismissed_at=now() WHERE source='downloads.import' AND scope='1/pack'`)
		check(t, err)
		t.Run("dismissed issue", func(t *testing.T) { assertSettledImportCoverage(t, locked, observed, Media{}, false) })
	})
}

func TestImportSettlementRejectsCatalogDeletionOfLinkWithOpenIssue(t *testing.T) {
	test := setup(t)
	test.lock(t, 1, func(locked *Locked) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		pollImport(t, locked, Item{ID: "film", Category: "films"}, Media{MovieID: 1})
		link := test.importLink(t)
		check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, testSession, link, "film.mkv", ImportTarget{MovieID: 1})
		}))
		assertSettledImportCoverage(t, locked, link, Media{MovieID: 1}, true)
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, []tasks.Issue{{Subject: "extra.mkv", Reason: ImportMultiEpisode}}))

		deletion, err := test.pool.Begin(ctx)
		check(t, err)
		defer func() { _ = deletion.Rollback(t.Context()) }()
		// Keep the cascade uncommitted and delay any issue read until after commit.
		_, err = deletion.Exec(ctx, `DELETE FROM movies WHERE id=1; LOCK TABLE issues IN ACCESS EXCLUSIVE MODE`)
		check(t, err)
		pid := deletion.Conn().PgConn().PID()
		type result struct {
			settled bool
			err     error
		}
		read := make(chan result, 1)
		go func() {
			_, settled, err := locked.SettledImportCoverage(ctx, testSession, link)
			read <- result{settled, err}
		}()

		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		committed := false
		for {
			select {
			case got := <-read:
				check(t, got.err)
				if !committed {
					t.Fatal("settlement read did not overlap the catalog deletion")
				}
				if got.settled {
					t.Fatal("link with an open issue appeared settled across catalog deletion")
				}
				assertSettledImportCoverage(t, locked, link, Media{}, false)
				return
			case <-ticker.C:
				var blocked bool
				check(t, test.pool.QueryRow(ctx, `SELECT EXISTS (
SELECT FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid))
)`, pid).Scan(&blocked))
				if blocked {
					check(t, deletion.Commit(ctx))
					committed = true
					ticker.Stop()
				}
			case <-ctx.Done():
				t.Fatalf("settlement read did not finish: %v", ctx.Err())
			}
		}
	})
}

func TestImportedRemovalDoesNotRecordFailureAfterStorageRetry(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, Item{ID: "film", Category: "films"}, Media{MovieID: 1})
		_, err := test.pool.Exec(ctx, `
INSERT INTO history(occurred_at,event,movie_id,source_title,download_id,data)
VALUES(now(),'imported',1,'file','film','{"client_id":1}');
CREATE FUNCTION refuse_link_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'storage failure'; END;
$$;
CREATE TRIGGER refuse_link_delete BEFORE DELETE ON activity_links
FOR EACH ROW EXECUTE FUNCTION refuse_link_delete();`)
		check(t, err)

		if err := locked.RemovedImported(ctx, []string{"film"}); !errors.Is(err, errData) {
			t.Fatalf("recording acknowledged deletion: got %v, want storage error", err)
		}
		test.count(t, `SELECT count(*) FROM activity_links WHERE item_id='film'`, 1)

		// The credit can no longer justify removal, but the acknowledged origin must survive the retry.
		_, err = test.pool.Exec(ctx, `
DELETE FROM history WHERE event='imported' AND download_id='film';
DROP TRIGGER refuse_link_delete ON activity_links;`)
		check(t, err)
		check(t, locked.FlushDeletes(ctx))
		test.count(t, `SELECT count(*) FROM activity_links WHERE item_id='film'`, 0)
		test.count(t, `SELECT count(*) FROM release_blocklist`, 0)
		test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 0)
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
