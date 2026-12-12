package activity

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func pollImport(t *testing.T, locked *Locked, item Item, media Media) {
	t.Helper()
	check(t, locked.Reconcile(t.Context(), testSession, "films", "tv", []Item{item}, func(context.Context, Item, bool, bool) (Identification, error) {
		return Identification{Media: media}, nil
	}))
}

func (test fixture) importLink(t *testing.T) Link {
	t.Helper()
	links, err := test.Links(t.Context(), 1)
	check(t, err)
	if len(links) != 1 {
		t.Fatalf("links = %+v", links)
	}
	return links[0]
}

func TestInspectionKeepsPredictionAndReleasesOnlyProvenMissingEpisodes(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "pack", Name: "Show.S01", Category: "tv"}
	predicted := Media{SeriesID: 1, EpisodeIDs: []int32{1, 2, 3}}
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, predicted)
		link := test.importLink(t)
		assertHolds := func(want []int32) {
			t.Helper()
			current := test.importLink(t)
			if !slices.Equal(current.EpisodeIDs, predicted.EpisodeIDs) || !slices.Equal(current.EffectiveEpisodeIDs, want) || current.Imported || !current.LinkedAt.Equal(link.LinkedAt) {
				t.Fatalf("expected prediction %v and effective coverage %v on same link; got %+v", predicted.EpisodeIDs, want, current)
			}
			reserved, err := test.Reservations(ctx)
			check(t, err)
			if len(want) == 0 && len(reserved) != 0 || len(want) > 0 && (len(reserved) != 1 || !slices.Equal(reserved[0].EpisodeIDs, want)) {
				t.Fatalf("reservations = %+v, want %v", reserved, want)
			}
		}
		assertHolds([]int32{1, 2, 3})
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{4}, false))
		assertHolds([]int32{1, 2, 3, 4})
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{4, 2, 1, 4}, true))
		// A normal poll must not mistake inspected coverage for a replacement attribution.
		pollImport(t, locked, item, predicted)
		assertHolds([]int32{1, 2, 4})
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{4}, false))
		assertHolds([]int32{1, 2, 4})
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{3}, false))
		assertHolds([]int32{1, 2, 3, 4})
		check(t, locked.RecordInspection(ctx, testSession, link, nil, true))
		assertHolds(nil)
		check(t, locked.Removed(ctx, []string{item.ID}))
	})
	test.count(t, `SELECT count(*) FROM history`, 0)
}

func TestImportCreditCommitsWithPublicationAndRejectsReplay(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "pack", Name: "Show.S01", Category: "tv"}
	predicted := Media{SeriesID: 1, EpisodeIDs: []int32{1, 2, 3}}
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, predicted)
		link := test.importLink(t)
		episode4 := ImportTarget{SeriesID: 1, EpisodeID: 4}
		credited, err := locked.ImportCredited(ctx, testSession, link, episode4)
		check(t, err)
		if credited {
			t.Fatal("an unpredicted matched episode should be eligible and uncredited")
		}
		abort := errors.New("publication aborted")
		publish := func(target ImportTarget, cancel error) error {
			return pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE episodes SET title='Published' WHERE id=$1`, target.EpisodeID); err != nil {
					return err
				}
				if err := locked.RecordImport(ctx, tx, testSession, link, "episode.mkv", target); err != nil {
					return err
				}
				return cancel
			})
		}
		if err := publish(episode4, abort); !errors.Is(err, abort) {
			t.Fatalf("publication did not reach the post-credit abort: %v", err)
		}
		test.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
		test.count(t, `SELECT count(*) FROM episodes WHERE title='Published'`, 0)
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{1, 2, 4}, true))
		for _, id := range []int32{1, 2, 4} {
			check(t, publish(ImportTarget{SeriesID: 1, EpisodeID: id}, nil))
		}
		credited, err = locked.ImportCredited(ctx, testSession, link, episode4)
		check(t, err)
		if !credited || !test.importLink(t).Imported {
			t.Fatal("all effective coverage was committed")
		}
		if err := publish(episode4, nil); !errors.Is(err, ErrImportCredited) {
			t.Fatalf("replay should not commit another publication: %v", err)
		}
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		for range 2 {
			pollImport(t, locked, item, predicted)
			if !test.importLink(t).Imported {
				t.Fatal("credit lost after polling a restarted store")
			}
			reserved, err := test.Reservations(ctx)
			check(t, err)
			if len(reserved) != 0 {
				t.Fatalf("published pack still reserved: %+v", reserved)
			}
		}
	})
	test.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 3)
	test.count(t, `SELECT count(DISTINCT episode_id) FROM history WHERE event='imported' AND download_id='pack' AND series_id=1 AND source_title='Show.S01' AND data::jsonb @> '{"client_id":1}' AND episode_id IN (1,2,4)`, 3)
}

func TestImportWritesRequireCurrentGenerationSessionAndEligibleTarget(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	_, err := test.pool.Exec(ctx, `INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
	 SELECT 4,4,'Other','other',overview,original_language,metadata_language,status,series_type,'/tv/other',season_folder,quality_profile_id,now() FROM series WHERE id=1;
	 INSERT INTO seasons VALUES(2,1,true);
	 INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) VALUES (2,1,1,5,'Foreign episode','')`)
	check(t, err)
	item := Item{ID: "pack", Name: "Show.S01", Category: "tv"}
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, Media{SeriesID: 1, EpisodeIDs: []int32{1}})
		stale := test.importLink(t)
		item.Name = "Show.S01E01E02"
		pollImport(t, locked, item, Media{SeriesID: 1, EpisodeIDs: []int32{1, 2}})
		live := test.importLink(t)
		valid := ImportTarget{SeriesID: 1, EpisodeID: 1}
		for _, tc := range []struct {
			name    string
			link    Link
			session uuid.UUID
			target  ImportTarget
		}{
			{"replacement generation", stale, testSession, valid},
			{"old session", live, uuid.New(), valid},
			{"movie instead of episode", live, testSession, ImportTarget{MovieID: 1}},
			{"other series episode", live, testSession, ImportTarget{SeriesID: 1, EpisodeID: 5}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := locked.ImportCredited(ctx, tc.session, tc.link, tc.target); !errors.Is(err, ErrConflict) {
					t.Fatalf("preflight returned %v", err)
				}
				err := pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
					return locked.RecordImport(ctx, tx, tc.session, tc.link, "episode.mkv", tc.target)
				})
				if !errors.Is(err, ErrConflict) {
					t.Fatalf("credit returned %v", err)
				}
			})
		}
		if err := locked.RecordInspection(ctx, testSession, stale, nil, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale inspection returned %v", err)
		}
		if err := locked.RecordInspection(ctx, testSession, live, []int32{5}, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("foreign episode inspection returned %v", err)
		}
		if got := test.importLink(t).EffectiveEpisodeIDs; !slices.Equal(got, []int32{1, 2}) {
			t.Fatalf("rejected pass changed holdings: %v", got)
		}
	})
	test.count(t, `SELECT count(*) FROM history`, 0)
}

func issueFor(t *testing.T, issues []ImportIssue, file string) ImportIssue {
	t.Helper()
	for _, issue := range issues {
		if issue.Subject == file {
			return issue
		}
	}
	t.Fatalf("no issue for %q in %+v", file, issues)
	return ImportIssue{}
}

func TestMovieAssignmentRequiresCurrentIssueAndKeepsHoldUntilCredit(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "movie", Name: "Movie", Category: "films"}
	const file = "a1b2c3.mkv"
	target := ImportTarget{MovieID: 1}
	reports := []tasks.Issue{{Subject: file, Reason: "unmatched_file"}, {Subject: "multiple.mkv", Reason: "multi_episode_file"}}
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, Media{MovieID: 1})
		link := test.importLink(t)
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports))
		reserved, err := test.Reservations(ctx)
		check(t, err)
		if len(reserved) != 1 || reserved[0].MovieID != 1 || reserved[0].Imported {
			t.Fatalf("unmatched movie must stay held: %+v", reserved)
		}
		issues, err := locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		previous := issueFor(t, issues, file).ID
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports[1:]))
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports))
		issues, err = locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		current := issueFor(t, issues, file).ID
		for _, tc := range []struct {
			name, file string
			id         int32
			target     ImportTarget
		}{
			{"stale issue instance", file, previous, target},
			{"mismatched subject", "not-listed.mkv", current, target},
			{"episode instead of movie", file, current, ImportTarget{SeriesID: 1, EpisodeID: 1}},
			{"another movie", file, current, ImportTarget{MovieID: 2}},
			{"multiple episodes in one file", "multiple.mkv", issueFor(t, issues, "multiple.mkv").ID, target},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := locked.AssignImportFile(ctx, testSession, link, tc.id, tc.file, tc.target); !errors.Is(err, ErrConflict) {
					t.Fatalf("assign returned %v", err)
				}
			})
		}
		if _, err := locked.RetryImportFile(ctx, testSession, link, current); !errors.Is(err, ErrConflict) {
			t.Fatalf("unmatched issue should not retry: %v", err)
		}
		test.count(t, `SELECT count(*) FROM import_assignments`, 0)
		check(t, locked.AssignImportFile(ctx, testSession, link, current, file, target))
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, Media{MovieID: 1})
		link := test.importLink(t)
		assignments, err := locked.ImportAssignments(ctx, testSession, link)
		check(t, err)
		if len(assignments) != 1 || assignments[file] != target {
			t.Fatalf("assignments after restart: %+v", assignments)
		}
		check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, testSession, link, file, assignments[file])
		}))
		issues, err := locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		if got := issueFor(t, issues, file); got.Reason != ImportUnmatchedFile {
			t.Fatalf("credit changed a non-failure issue before reconciliation: %+v", got)
		}
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports[1:]))
		if !test.importLink(t).Imported {
			t.Fatal("credited movie must show as imported")
		}
		issues, err = locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		if len(issues) != 1 || issues[0].Reason != "multi_episode_file" {
			t.Fatalf("import should only clear its resolved issue: %+v", issues)
		}
	})
	test.count(t, `SELECT count(*) FROM history WHERE event='imported' AND movie_id=1 AND episode_id IS NULL`, 1)
}

func TestRetryChecksFailureIssueAndLeavesItForPassReconciliation(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "upgrade", Name: "Show.S01", Category: "tv"}
	prediction := Media{SeriesID: 1, EpisodeIDs: []int32{1, 2, 3}}
	reports := []tasks.Issue{
		{Subject: "upgrade.mkv", Reason: "transcode_failed", Params: map[string]string{"error": "invalid data"}},
		{Subject: "hardlink.mkv", Reason: "import_failed"},
		{Subject: "old.mkv", Reason: "not_an_upgrade"},
	}
	var failure ImportIssue
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, prediction)
		link := test.importLink(t)
		check(t, locked.RecordInspection(ctx, testSession, link, []int32{4}, true))
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports))
		issues, err := locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		failure = issueFor(t, issues, "upgrade.mkv")
		if failure.Params["error"] != "invalid data" {
			t.Fatalf("failure params = %v, want invalid data", failure.Params)
		}
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, prediction)
		link := test.importLink(t)
		reserved, err := test.Reservations(ctx)
		check(t, err)
		if len(reserved) != 1 || !slices.Equal(reserved[0].EpisodeIDs, []int32{4}) {
			t.Fatalf("matched episode awaiting retry must remain held: %+v", reserved)
		}
		issues, err := locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		if got := issueFor(t, issues, "upgrade.mkv"); !reflect.DeepEqual(got, failure) {
			t.Fatalf("failure before explicit retry: %+v, want %+v", got, failure)
		}
		test.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
		if _, err := locked.RetryImportFile(ctx, testSession, link, issueFor(t, issues, "old.mkv").ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("not-an-upgrade issue should not retry: %v", err)
		}
		for _, file := range []string{"upgrade.mkv", "hardlink.mkv"} {
			got, err := locked.RetryImportFile(ctx, testSession, link, issueFor(t, issues, file).ID)
			check(t, err)
			if got != file {
				t.Fatalf("retry file: got %q want %q", got, file)
			}
		}
		issues, err = locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		if got := issueFor(t, issues, "upgrade.mkv"); !reflect.DeepEqual(got, failure) {
			t.Fatalf("retry authorization should not consume the issue: %+v", got)
		}
		reports[0].Reason = "import_failed"
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports))
		if _, err := locked.RetryImportFile(ctx, testSession, link, failure.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("superseded failure issue should not retry a different failure: %v", err)
		}
		issues, err = locked.ImportIssues(ctx, testSession, link)
		check(t, err)
		currentID := issueFor(t, issues, "upgrade.mkv").ID
		subject, err := locked.RetryImportFile(ctx, testSession, link, currentID)
		check(t, err)
		check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, testSession, link, subject, ImportTarget{SeriesID: 1, EpisodeID: 4})
		}))
		if _, err := locked.RetryImportFile(ctx, testSession, link, currentID); !errors.Is(err, ErrConflict) {
			t.Fatalf("credited issue should not retry before reconciliation: %v", err)
		}
		check(t, locked.ReconcileImportIssues(ctx, testSession, link, reports[1:]))
		test.count(t, `SELECT count(*) FROM history WHERE event='imported' AND episode_id=4`, 1)
	})
}

func TestProvenAliasPreservesImportStateAndRemovalUsesEffectiveHolds(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "v1", Name: "Show.S01", Category: "tv", AlternateID: "v2"}
	predicted := Media{SeriesID: 1, EpisodeIDs: []int32{1, 3}}
	episode4 := ImportTarget{SeriesID: 1, EpisodeID: 4}
	const file = "unmatched.mkv"
	var original Link
	var failure ImportIssue
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, predicted)
		original = test.importLink(t)
		check(t, locked.ReconcileImportIssues(ctx, testSession, original, []tasks.Issue{{Subject: file, Reason: "ambiguous"}}))
		issues, err := locked.ImportIssues(ctx, testSession, original)
		check(t, err)
		check(t, locked.AssignImportFile(ctx, testSession, original, issueFor(t, issues, file).ID, file, episode4))
		check(t, locked.RecordInspection(ctx, testSession, original, []int32{2, 4}, true))
		check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, testSession, original, file, episode4)
		}))
		check(t, locked.ReconcileImportIssues(ctx, testSession, original, []tasks.Issue{
			{Subject: "episode2.mkv", Reason: "not_an_upgrade"}, {Subject: "extra.mkv", Reason: "transcode_failed"},
		}))
		issues, err = locked.ImportIssues(ctx, testSession, original)
		check(t, err)
		failure = issueFor(t, issues, "extra.mkv")
	})
	test.Store = NewStore(test.pool)
	test.lock(t, 1, func(locked *Locked) {
		item.ID, item.AlternateID = "v2", "v1"
		predicted.EpisodeIDs = []int32{1, 2, 3}
		pollImport(t, locked, item, predicted)
		current := test.importLink(t)
		if current.ItemID != "v2" || !current.LinkedAt.Equal(original.LinkedAt) || !slices.Equal(current.EpisodeIDs, predicted.EpisodeIDs) || !slices.Equal(current.EffectiveEpisodeIDs, []int32{2, 4}) {
			t.Fatalf("rekeyed link must refresh prediction and preserve generation and holdings: %+v", current)
		}
		assignments, err := locked.ImportAssignments(ctx, testSession, current)
		check(t, err)
		if assignments[file] != episode4 {
			t.Fatalf("alias lost the assignment: %+v", assignments)
		}
		credited, err := locked.ImportCredited(ctx, testSession, current, episode4)
		check(t, err)
		if !credited {
			t.Fatal("alias lost credit recorded against the old queue key")
		}
		if _, err := locked.RetryImportFile(ctx, testSession, original, failure.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("retry using stale queue key: %v", err)
		}
		if got, err := locked.RetryImportFile(ctx, testSession, current, failure.ID); err != nil || got != failure.Subject {
			t.Fatalf("rekeyed retry issue: got %q, err %v", got, err)
		}
		// Catalog removals are filtered out of Links before the poll, but the stored prediction must also shrink.
		_, err = test.pool.Exec(ctx, `DELETE FROM episodes WHERE id=3`)
		check(t, err)
		predicted.EpisodeIDs = []int32{1, 2}
		pollImport(t, locked, item, predicted)
		test.count(t, `SELECT count(*) FROM activity_links WHERE item_id='v2' AND episode_ids=ARRAY[1,2] AND inspected_episode_ids=ARRAY[2,4]`, 1)
		reserved, err := test.Reservations(ctx)
		check(t, err)
		if len(reserved) != 1 || !slices.Equal(reserved[0].EpisodeIDs, []int32{2}) {
			t.Fatalf("not-an-upgrade episode should still be held: %+v", reserved)
		}
		check(t, locked.Removed(ctx, []string{item.ID}))
	})
	test.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import'`, 0)
	test.count(t, `SELECT count(*) FROM import_assignments`, 0)
	test.count(t, `SELECT count(*) FROM history WHERE event='download_failed'`, 1)
	test.count(t, `SELECT count(*) FROM history WHERE event='download_failed' AND episode_id=2`, 1)
}

func TestProvenAliasDoesNotPreserveAttributionToDifferentTitle(t *testing.T) {
	test := setup(t)
	item := Item{ID: "v1", Name: "Movie", Category: "films", AlternateID: "v2"}
	test.lock(t, 1, func(locked *Locked) {
		pollImport(t, locked, item, Media{MovieID: 1})
		old := test.importLink(t)
		item.ID, item.AlternateID = "v2", "v1"
		pollImport(t, locked, item, Media{MovieID: 2})
		current := test.importLink(t)
		if current.ItemID != item.ID || current.AlternateID != item.AlternateID || current.MovieID != 2 || current.LinkedAt.Equal(old.LinkedAt) {
			t.Fatalf("alias rematch must start a new attribution to movie 2: %+v", current)
		}
	})
}

func TestReplacementAttributionRetiresDecisionsAndStartsUninspected(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	item := Item{ID: "pack", Name: "Show.S01", Category: "tv"}
	target := ImportTarget{SeriesID: 1, EpisodeID: 4}
	reports := []tasks.Issue{{Subject: "file.mkv", Reason: "unmatched_file"}}
	test.lock(t, 1, func(locked *Locked) {
		prediction := Media{SeriesID: 1, EpisodeIDs: []int32{2, 4}}
		pollImport(t, locked, item, prediction)
		old := test.importLink(t)
		check(t, locked.ReconcileImportIssues(ctx, testSession, old, reports))
		issues, err := locked.ImportIssues(ctx, testSession, old)
		check(t, err)
		oldID := issueFor(t, issues, "file.mkv").ID
		check(t, locked.AssignImportFile(ctx, testSession, old, oldID, "file.mkv", target))
		check(t, locked.RecordInspection(ctx, testSession, old, []int32{4}, true))
		check(t, pgx.BeginFunc(ctx, test.pool, func(tx pgx.Tx) error {
			return locked.RecordImport(ctx, tx, testSession, old, "file.mkv", target)
		}))
		item.Name = "Show.S01.1080p"
		pollImport(t, locked, item, prediction)
		newLink := test.importLink(t)
		if newLink.LinkedAt.Equal(old.LinkedAt) || newLink.Imported || !slices.Equal(newLink.EffectiveEpisodeIDs, []int32{2, 4}) {
			t.Fatalf("replacement did not fall back to its own prediction: %+v", newLink)
		}
		credited, err := locked.ImportCredited(ctx, testSession, newLink, target)
		check(t, err)
		if credited {
			t.Fatal("replacement inherited old credit")
		}
		assignments, err := locked.ImportAssignments(ctx, testSession, newLink)
		check(t, err)
		if len(assignments) != 0 {
			t.Fatalf("replacement inherited old assignments: %+v", assignments)
		}
		check(t, locked.ReconcileImportIssues(ctx, testSession, newLink, reports))
		if err := locked.AssignImportFile(ctx, testSession, newLink, oldID, "file.mkv", target); !errors.Is(err, ErrConflict) {
			t.Fatalf("old issue assigned file to replacement: %v", err)
		}
		if err := locked.ReconcileImportIssues(ctx, testSession, old, nil); !errors.Is(err, ErrConflict) {
			t.Fatalf("stale pass reconciled replacement issues: %v", err)
		}
		test.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import'`, 1)
	})
}

func TestCatalogDeletionReleasesImportIssueScope(t *testing.T) {
	test := setup(t)
	ctx := t.Context()
	for _, id := range []int32{1, 2} {
		test.lock(t, id, func(locked *Locked) {
			item := Item{ID: "same-key", Category: "films"}
			pollImport(t, locked, item, Media{MovieID: id})
			links, err := test.Links(ctx, id)
			check(t, err)
			check(t, locked.ReconcileImportIssues(ctx, testSession, links[0], []tasks.Issue{{Subject: "film.mkv", Reason: "import_failed"}}))
		})
	}
	_, err := test.pool.Exec(ctx, `DELETE FROM movies WHERE id=1`)
	check(t, err)
	test.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import' AND scope='1/same-key'`, 0)
	test.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import' AND scope='2/same-key'`, 1)
}
