package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPublicationSurvivesProcessDeath(t *testing.T) {
	if point := os.Getenv("ARMADARR_TEST_PUBLICATION_CRASH"); point != "" {
		crashPublisher(t, point)
		return
	}
	for _, point := range []string{"staging", "prepared", "first-install", "committed", "rollback", "delete-backup", "delete-commit"} {
		t.Run(point, func(t *testing.T) {
			fixture := newEpisodePublicationFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := osexec.CommandContext(ctx, os.Args[0], "-test.run=^TestPublicationSurvivesProcessDeath$") //nolint:gosec // re-execute this test binary, not a user-supplied command.
			cmd.Env = append(os.Environ(), "ARMADARR_TEST_PUBLICATION_CRASH="+point, "ARMADARR_TEST_PUBLICATION_DB="+fixture.lib.store.pool.Config().ConnString())
			out, err := cmd.CombinedOutput()
			var killed *osexec.ExitError
			if ctx.Err() != nil || !errors.As(err, &killed) || killed.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("publisher did not reach %s: %v\n%s", point, err, out)
			}
			var phase string
			var id int32
			if err := fixture.lib.store.pool.QueryRow(ctx, `SELECT id,phase FROM file_publications`).Scan(&id, &phase); err != nil {
				t.Fatal(err)
			}
			wantPhase := "prepared"
			switch point {
			case "staging":
				wantPhase = "staging"
			case "committed", "delete-commit":
				wantPhase = "committed"
			}
			if phase != wantPhase {
				t.Fatalf("crash at %s left %q", point, phase)
			}
			if err := fixture.lib.RecoverPublications(ctx); err != nil {
				t.Fatal(err)
			}
			if point == "delete-backup" || point == "delete-commit" {
				fixture.assertDeletion(t, point == "delete-commit")
				if err := fixture.lib.RecoverPublications(ctx); err != nil {
					t.Fatal(err)
				}
				fixture.assertDeletion(t, point == "delete-commit")
				return
			}
			fixture.assertRelease(t, point == "committed")
			if _, err = os.Stat(filepath.Join(fixture.root.Path, publicationDir(id))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("orphaned work: %v", err)
			}
			manager := startScanManager(t, fixture.lib.store.pool, fixture.lib)
			requestScan(t, manager, fixture.lib.scanJob)
			fixture.assertRelease(t, point == "committed")
		})
	}
}

func crashPublisher(t *testing.T, point string) {
	pool, err := pgxpool.New(t.Context(), os.Getenv("ARMADARR_TEST_PUBLICATION_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fixture := loadEpisodePublicationFixture(t, pool)
	disk := nativeDisk()
	disk.rename = func(from *os.File, src string, destination *os.File, dst string) error {
		if point == "prepared" {
			killPublisher(t)
		}
		err := renameExclusive(from, src, destination, dst)
		if err != nil {
			return err
		}
		if point == "delete-backup" && src == episodeSub {
			killPublisher(t)
		}
		if point == "first-install" && dst == episodeVideo && filepath.Base(filepath.Clean(from.Name())) == "stage" || point == "rollback" && dst == episodeSub && filepath.Base(filepath.Clean(destination.Name())) == "stage" {
			killPublisher(t)
		}
		return nil
	}
	commit := func(transaction pgx.Tx, ctx context.Context) error {
		err := transaction.Commit(ctx)
		if err == nil && (point == "committed" || point == "delete-commit") {
			killPublisher(t)
		}
		return err
	}
	if point == "delete-backup" || point == "delete-commit" {
		err = fixture.deleteSubtitle(t, disk, commit)
	} else {
		err = fixture.publish(t, point, disk, commit)
	}
	t.Fatalf("did not interrupt %s: %v", point, err)
}

func (fixture *episodePublicationFixture) deleteSubtitle(t *testing.T, disk publicationDisk, commit func(pgx.Tx, context.Context) error) error {
	t.Helper()
	ctx := t.Context()
	operation, err := fixture.lib.BeginPublication(ctx, fixture.root.ID, "Show")
	if err != nil {
		return err
	}
	return operation.finish(ctx, func() (PublicationPlan, error) {
		path := filepath.Join("Show", episodeSub)
		info, err := fs.Stat(os.DirFS(fixture.root.Path), path)
		if err != nil {
			return PublicationPlan{}, err
		}
		return PublicationPlan{Backups: []PublicationBackup{{Path: path, Identity: IdentifyFile(info)}}}, nil
	}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH removed AS (DELETE FROM subtitle_files WHERE media_file_id=$1 RETURNING id)
			INSERT INTO history(occurred_at,event,series_id,episode_id,source_title,data)
			SELECT now(),'subtitle_deleted',$2,$3,$4,'{}' FROM removed`, fixture.oldFile, fixture.target.SeriesID, fixture.target.EpisodeID, episodeSub)
		return err
	}, disk, commit)
}

func (fixture *episodePublicationFixture) assertDeletion(t *testing.T, deleted bool) {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Show/"+episodeSub)
	if deleted && !errors.Is(err, fs.ErrNotExist) || !deleted && (err != nil || string(data) != "old "+episodeSub) {
		t.Fatalf("deleted=%t: sidecar = %q, %v", deleted, data, err)
	}
	var rows, events int
	err = fixture.lib.store.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM subtitle_files),
		(SELECT count(*) FROM history WHERE event='subtitle_deleted')`).Scan(&rows, &events)
	if err != nil || rows+events != 1 || (events == 1) != deleted {
		t.Fatalf("deleted=%t: rows=%d events=%d, %v", deleted, rows, events, err)
	}
	assertJournalCount(t, fixture.lib, 0)
}

func TestSubtitleDeletionRestoresBackupOnRejectedCommit(t *testing.T) {
	fixture := newEpisodePublicationFixture(t)
	exec(t, fixture.lib.store.pool, `CREATE TABLE deferred_catalog_write (movie_id integer REFERENCES movies DEFERRABLE INITIALLY DEFERRED)`)
	err := fixture.deleteSubtitle(t, nativeDisk(), func(tx pgx.Tx, ctx context.Context) error {
		if _, err := tx.Exec(ctx, `INSERT INTO deferred_catalog_write VALUES(-1)`); err != nil {
			t.Fatalf("fixture did not defer validation: %v", err)
		}
		return tx.Commit(ctx)
	})
	checkState(t, err, "23503")
	fixture.assertDeletion(t, false)
}

func killPublisher(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {}
}

func TestPublicationResolvesLostCommitAcknowledgement(t *testing.T) {
	for _, scenario := range []struct {
		name                 string
		loseAck, loseJournal bool
		wantCalls            int
	}{
		{"journal confirms lost acknowledgement", true, false, 1},
		{"acknowledged commit with unreadable journal", false, true, 1},
		{"neither source confirms commit", true, true, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newEpisodePublicationFixture(t)
			calls := 0
			fixture.lib.published = func() { calls++ }
			err := fixture.publish(t, "", nativeDisk(), func(transaction pgx.Tx, ctx context.Context) error {
				if err := transaction.Commit(ctx); err != nil {
					return err
				}
				if scenario.loseJournal {
					exec(t, fixture.lib.store.pool, `ALTER TABLE file_publications RENAME TO offline_journal`)
				}
				if scenario.loseAck {
					return io.ErrUnexpectedEOF
				}
				return nil
			})
			if scenario.loseJournal {
				if err == nil {
					t.Fatal("unreadable phase treated as success")
				}
				exec(t, fixture.lib.store.pool, `ALTER TABLE offline_journal RENAME TO file_publications`)
				assertJournalCount(t, fixture.lib, 1)
				err = fixture.lib.RecoverPublications(t.Context())
			}
			if err != nil {
				t.Fatal(err)
			}
			fixture.assertRelease(t, true)
			if calls != scenario.wantCalls {
				t.Fatalf("hook calls = %d, want %d", calls, scenario.wantCalls)
			}
		})
	}
}

func TestPublicationRollsBackFailedDirectorySync(t *testing.T) {
	fixture := newEpisodePublicationFixture(t)
	disk := nativeDisk()
	syncFailed := false
	disk.sync = func(file *os.File) error {
		if !syncFailed {
			contents, _ := fs.ReadFile(os.DirFS(fixture.root.Path), "Show/"+episodeVideo)
			if string(contents) == "upgraded "+episodeVideo {
				syncFailed = true
				return syscall.EIO
			}
		}
		return file.Sync()
	}
	err := fixture.publish(t, "", disk, pgx.Tx.Commit)
	if !syncFailed || !errors.Is(err, syscall.EIO) {
		t.Fatalf("expected install fsync error: %v", err)
	}
	fixture.assertRelease(t, false)
}

func TestPublicationReturnsRacingReplacementWithoutOverwritingAnOccupant(t *testing.T) {
	for _, occupied := range []bool{false, true} {
		t.Run(fmt.Sprint("original-name-occupied=", occupied), func(t *testing.T) {
			fixture := newPubFixture(t)
			file := filepath.Join(fixture.root.Path, "Film/film.mp4")
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			alternate := filepath.Join(fixture.root.Path, "swapped.mp4")
			if err = os.WriteFile(alternate, []byte("alt film.mp4"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err = os.Chtimes(alternate, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			replacement, err := os.Stat(alternate)
			if err != nil || IdentifyFile(replacement) == IdentifyFile(info) || !replacement.ModTime().Equal(info.ModTime()) || replacement.Size() != info.Size() {
				t.Fatalf("bad replacement fixture: %v", err)
			}
			disk := nativeDisk()
			disk.rename = func(from *os.File, src string, destination *os.File, dst string) error {
				swapping := src == "film.mp4" && dst == "backup-0"
				if swapping {
					if err := os.Rename(alternate, file); err != nil {
						return err
					}
				}
				err := renameExclusive(from, src, destination, dst)
				if err == nil && swapping && occupied {
					err = os.WriteFile(file, []byte("untouched occupant"), 0o600)
				}
				return err
			}
			err = fixture.operation.finish(t.Context(), fixture.recheck, func(pgx.Tx) error { t.Fatal("catalog callback ran for replaced inode"); return nil }, disk, pgx.Tx.Commit)
			if err == nil {
				t.Fatal("accepted a different inode")
			}
			if occupied {
				b, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Film/film.mp4")
				if err != nil || string(b) != "untouched occupant" {
					t.Fatalf("overwrote occupant: %q %v", b, err)
				}
				assertJournalCount(t, fixture.lib, 1)
				if err = os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if err = fixture.lib.RecoverPublications(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			actual, err := os.Stat(file)
			if err != nil || !os.SameFile(actual, replacement) {
				t.Fatalf("lost replacement %v: %v", actual, err)
			}
			assertJournalCount(t, fixture.lib, 0)
		})
	}
}

func TestPublicationRecheckCanReadCatalogBeforeTheWriteTransaction(t *testing.T) {
	fixture := newPubFixture(t)
	config := fixture.lib.store.pool.Config()
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	fixture.operation.library = New(NewStore(pool), Dependencies{})
	err = fixture.operation.Finish(t.Context(), func() (PublicationPlan, error) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		var present bool
		err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM media_files WHERE movie_id=$1)`, fixture.movie).Scan(&present)
		if !present && err == nil {
			return PublicationPlan{}, errors.New("old catalog entry missing")
		}
		return fixture.plan, err
	}, func(transaction pgx.Tx) error { return fixture.catalog(t, transaction) })
	if err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, true)
}

func TestPublicationNeverReplacesAnUnplannedDestination(t *testing.T) {
	fixture := newPubFixture(t)
	fixture.plan.Backups = fixture.plan.Backups[:1]
	err := fixture.operation.Finish(t.Context(), fixture.recheck, func(pgx.Tx) error { t.Fatal("catalog callback despite an occupied destination"); return nil })
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("occupied subtitle: %v", err)
	}
	fixture.assertRelease(t, false)
}

func TestPublicationRollsBackCommitRejectedByPostgres(t *testing.T) {
	fixture := newPubFixture(t)
	fixture.lib.published = func() { t.Error("publication hook called after a rolled-back commit") }
	exec(t, fixture.lib.store.pool, `CREATE TABLE deferred_catalog_write (movie_id integer REFERENCES movies DEFERRABLE INITIALLY DEFERRED)`)
	err := fixture.operation.Finish(t.Context(), fixture.recheck, func(transaction pgx.Tx) error {
		if err := fixture.catalog(t, transaction); err != nil {
			return err
		}
		if _, err := transaction.Exec(t.Context(), `INSERT INTO deferred_catalog_write VALUES(-1)`); err != nil {
			t.Fatalf("fixture did not defer validation: %v", err)
		}
		return nil
	})
	checkState(t, err, "23503")
	fixture.assertRelease(t, false)
}

func TestPublicationRecoveryRefusesUnidentifiedInstalledFile(t *testing.T) {
	fixture := newUnstagedFixture(t)
	notes := writeScanFile(t, fixture.root.Path, "Film/notes.txt")
	manager := startScanManager(t, fixture.lib.store.pool, fixture.lib)
	requestScan(t, manager, fixture.lib.scanJob)
	issue := scanIssueForSubject(t, fixture.lib.taskStore, scanTaskName, notes)
	fixture.stageFiles(t)
	installed := filepath.Join(fixture.root.Path, "Film/film.mp4")
	saved := filepath.Join(fixture.root.Path, ".saved-install")
	err := fixture.operation.Finish(t.Context(), fixture.recheck, func(pgx.Tx) error {
		if err := os.Rename(installed, saved); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(installed, []byte("unrelated file"), 0o600); err != nil {
			t.Fatal(err)
		}
		return errors.New("rollback after external change")
	})
	if err == nil {
		t.Fatal("expected retained journal")
	}
	assertJournalCount(t, fixture.lib, 1)
	if err = fixture.lib.RecoverPublications(t.Context()); err != nil {
		t.Fatal(err)
	}
	assertJournalCount(t, fixture.lib, 1)
	// A later scan must not clear the recovery warning or the title's prior
	// issues, and their normal delete action must not mutate a guarded title.
	requestScan(t, manager, fixture.lib.scanJob)
	checkScanIssues(t, fixture.lib.taskStore, fixture.root, map[string]string{"Film": "publication_recovery_blocked", "Film/notes.txt": "unexpected_file"})
	if err = fixture.lib.DeleteIssueFile(t.Context(), issue.ID); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("delete issue file while recovery is blocked: %v", err)
	}
	if b, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Film/notes.txt"); err != nil || string(b) != "fixture" {
		t.Fatalf("guarded issue file: %q, %v", b, err)
	}
	data, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Film/film.mp4")
	if err != nil || string(data) != "unrelated file" {
		t.Fatalf("unrelated file = %q: %v", data, err)
	}
	if err = os.Remove(installed); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(saved, installed); err != nil {
		t.Fatal(err)
	}
	if err = fixture.lib.RecoverPublications(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, false)
}

func TestPublicationReturnsSymlinkSwappedInDuringBackupWithoutFollowingIt(t *testing.T) {
	fixture := newPubFixture(t)
	path := filepath.Join(fixture.root.Path, "Film/film.mp4")
	target := writeScanFile(t, t.TempDir(), "outside.mkv")
	disk := nativeDisk()
	disk.rename = func(from *os.File, src string, destination *os.File, dst string) error {
		if dst == "backup-0" {
			if err := os.Remove(path); err != nil {
				return err
			}
			if err := os.Symlink(target, path); err != nil {
				return err
			}
		}
		return renameExclusive(from, src, destination, dst)
	}
	err := fixture.operation.finish(t.Context(), fixture.recheck, func(pgx.Tx) error { t.Fatal("symlink accepted for publication"); return nil }, disk, pgx.Tx.Commit)
	if err == nil {
		t.Fatal("accepted changed source")
	}
	link, err := os.Readlink(path)
	if err != nil || link != target {
		t.Fatalf("symlink at original name = %q, %v", link, err)
	}
	assertJournalCount(t, fixture.lib, 0)
}

func TestPublicationLeavesAnInstallDestinationChangedBeforeVerification(t *testing.T) {
	fixture := newPubFixture(t)
	path := filepath.Join(fixture.root.Path, "Film/film.mp4")
	disk := nativeDisk()
	disk.rename = func(source *os.File, src string, destination *os.File, dst string) error {
		if err := renameExclusive(source, src, destination, dst); err != nil {
			return err
		}
		if dst == "film.mp4" && filepath.Base(filepath.Clean(source.Name())) == "stage" {
			if err := os.Rename(path, filepath.Join(fixture.root.Path, "moved-output")); err != nil {
				return err
			}
			return os.WriteFile(path, []byte("operator replacement"), 0o600)
		}
		return nil
	}
	err := fixture.operation.finish(t.Context(), fixture.recheck, func(pgx.Tx) error { t.Fatal("committed against a changed destination"); return nil }, disk, pgx.Tx.Commit)
	if err == nil {
		t.Fatal("accepted changed destination")
	}
	data, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Film/film.mp4")
	if err != nil || string(data) != "operator replacement" {
		t.Fatalf("unrelated destination = %q, %v", data, err)
	}
	assertJournalCount(t, fixture.lib, 1)
}
