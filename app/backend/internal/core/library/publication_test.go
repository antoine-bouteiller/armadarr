package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPublicationPinsRegisteredRoot(t *testing.T) {
	pool := newPool(t)
	lib := New(NewStore(pool), Dependencies{})
	root, err := lib.AddRootFolder(t.Context(), MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO file_publications(root_folder_id,manifest) VALUES($1,'{}')`, root.ID)
	_, err = pool.Exec(t.Context(), `DELETE FROM root_folders WHERE id=$1`, root.ID)
	checkState(t, err, "23503")
}

func TestPublicationStagingIsExclusiveAndDiscardable(t *testing.T) {
	pool := newPool(t)
	lib := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, lib, MediaMovie)
	writeScanFile(t, root.Path, "Film/film.mkv")
	insertMovie(t, pool, insertProfile(t, pool, "movie", "Movie"), 1, filepath.Join(root.Path, "Film"))
	operation, err := lib.BeginPublication(t.Context(), root.ID, "Film")
	if err != nil {
		t.Fatal(err)
	}
	stage := operation.Stage().Name()
	if err := operation.Stage().WriteFile("out.mp4", []byte("scratch"), 0o600); err != nil {
		t.Fatal(err)
	}
	var phase string
	if err := pool.QueryRow(t.Context(), `SELECT phase FROM file_publications WHERE root_folder_id=$1`, root.ID).Scan(&phase); err != nil || phase != "staging" {
		t.Fatalf("phase = %q, %v", phase, err)
	}
	if _, err := lib.BeginPublication(t.Context(), root.ID, "Film"); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("second publisher: %v", err)
	}
	if err := operation.Discard(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("discard left stage: %v", err)
	}
	assertJournalCount(t, lib, 0)
}

func TestBeginPublicationCanRetryAfterScratchParentRefused(t *testing.T) {
	fixture := newUnstagedFixture(t)
	ctx := t.Context()
	// Even a symlink within the registered root is not a usable scratch parent.
	// The operation must give up its reservation, not unlink the operator's entry.
	base := filepath.Join(fixture.root.Path, ".armadarr")
	if err := os.Symlink("Film", base); err != nil {
		t.Fatal(err)
	}
	if op, err := fixture.lib.BeginPublication(ctx, fixture.root.ID, "Film"); err == nil || op != nil {
		t.Fatalf("began publication through symlink: op=%v err=%v", op, err)
	}
	if target, err := os.Readlink(base); err != nil || target != "Film" {
		t.Fatalf("scratch parent changed: %q, %v", target, err)
	}
	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	op, err := fixture.lib.BeginPublication(ctx, fixture.root.ID, "Film")
	if err != nil {
		t.Fatalf("same-title retry after fixing scratch parent: %v", err)
	}
	if err := op.Discard(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, false)
}

func TestBeginPublicationDiscardsEmptyWorkAfterStageMkdirFails(t *testing.T) {
	fixture := newUnstagedFixture(t)
	ctx := t.Context()
	base := filepath.Join(fixture.root.Path, ".armadarr")
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	// Allow creation of the work directory, but not its stage child. Restore
	// the process umask before retrying or running any other test.
	begin := func() (*Publication, error) {
		mask := syscall.Umask(0o200)
		defer syscall.Umask(mask)
		return fixture.lib.BeginPublication(ctx, fixture.root.ID, "Film")
	}
	if op, err := begin(); !errors.Is(err, fs.ErrPermission) || op != nil {
		t.Fatalf("create stage inside read-only work: op=%v err=%v", op, err)
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("abandoned work: %v, %v", entries, err)
	}
	assertJournalCount(t, fixture.lib, 0)
	op, err := fixture.lib.BeginPublication(ctx, fixture.root.ID, "Film")
	if err != nil {
		t.Fatalf("same-title retry after restoring permissions: %v", err)
	}
	if err := op.Discard(ctx); err != nil {
		t.Fatal(err)
	}
}

func assertJournalCount(t *testing.T, lib *Library, want int) {
	t.Helper()
	var count int
	if err := lib.store.pool.QueryRow(t.Context(), `SELECT count(*) FROM file_publications`).Scan(&count); err != nil || count != want {
		t.Fatalf("journal rows=%d want %d: %v", count, want, err)
	}
}

type pubFixture struct {
	lib       *Library
	root      RootFolder
	operation *Publication
	movie     int32
	plan      PublicationPlan
}

var pubNames = []string{"film.mp4", "film.en.srt"}

func newPubFixture(t *testing.T) *pubFixture {
	t.Helper()
	fixture := newUnstagedFixture(t)
	fixture.stageFiles(t)
	return fixture
}

func newUnstagedFixture(t *testing.T) *pubFixture {
	t.Helper()
	lib := New(NewStore(newPool(t)), Dependencies{})
	root := scanRootForTest(t, lib, MediaMovie)
	if err := os.Mkdir(filepath.Join(root.Path, "Film"), 0o700); err != nil {
		t.Fatal(err)
	}
	fixture := &pubFixture{lib: lib, root: root, movie: insertMovie(t, lib.store.pool, insertProfile(t, lib.store.pool, "movie", "Movie"), 1, filepath.Join(root.Path, "Film"))}
	for _, name := range pubNames {
		if err := os.WriteFile(filepath.Join(root.Path, "Film", name), []byte("old "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, lib.store.pool, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES($1,$2,12,now(),'Unknown',1,now())`, fixture.movie, filepath.Join(root.Path, "Film/film.mp4"))
	return fixture
}

func (fixture *pubFixture) stageFiles(t *testing.T) {
	t.Helper()
	var err error
	fixture.operation, err = fixture.lib.BeginPublication(t.Context(), fixture.root.ID, "Film")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pubNames {
		path := "Film/" + name
		info, err := os.Stat(filepath.Join(fixture.root.Path, path))
		if err != nil {
			t.Fatal(err)
		}
		fixture.plan.Backups = append(fixture.plan.Backups, PublicationBackup{path, IdentifyFile(info)})
		if err := fixture.operation.Stage().WriteFile(name, []byte("upgraded "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		fixture.plan.Installs = append(fixture.plan.Installs, PublicationInstall{name, path})
	}
}
func (fixture *pubFixture) recheck() (PublicationPlan, error) { return fixture.plan, nil }
func (fixture *pubFixture) catalog(t *testing.T, transaction pgx.Tx) error {
	_, err := transaction.Exec(t.Context(), `UPDATE media_files SET size_bytes=17 WHERE movie_id=$1`, fixture.movie)
	return err
}

func (fixture *pubFixture) assertRelease(t *testing.T, newRelease bool) {
	t.Helper()
	prefix, size := "old ", 12
	if newRelease {
		prefix, size = "upgraded ", 17
	}
	for _, name := range pubNames {
		b, err := fs.ReadFile(os.DirFS(fixture.root.Path), "Film/"+name)
		if err != nil || string(b) != prefix+name {
			t.Fatalf("%s = %q: %v", name, b, err)
		}
	}
	var got int
	if err := fixture.lib.store.pool.QueryRow(t.Context(), `SELECT size_bytes FROM media_files WHERE movie_id=$1`, fixture.movie).Scan(&got); err != nil || got != size {
		t.Fatalf("catalog size=%d, want %d, err=%v", got, size, err)
	}
	assertJournalCount(t, fixture.lib, 0)
}

func TestPublicationCommitsOrRollsBackWholeRelease(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprint("reject=", reject), func(t *testing.T) {
			fixture := newPubFixture(t)
			refused := errors.New("rejected catalog write")
			err := fixture.operation.Finish(t.Context(), fixture.recheck, func(transaction pgx.Tx) error {
				if err := fixture.catalog(t, transaction); err != nil {
					return err
				}
				if reject {
					return refused
				}
				return nil
			})
			if reject && !errors.Is(err, refused) || !reject && err != nil {
				t.Fatalf("finish: %v", err)
			}
			fixture.assertRelease(t, !reject)
		})
	}
}

func TestPublicationGuardsRetainedTitleAgainstScanAndRemoval(t *testing.T) {
	ctx := t.Context()
	lib := New(NewStore(newPool(t)), Dependencies{})
	pool := lib.store.pool
	root := scanRootForTest(t, lib, MediaSeries)
	path := filepath.Join(root.Path, "Show")
	id := insertSeries(t, pool, insertProfile(t, pool, "series", "Series"), 1, path)
	exec(t, pool, `INSERT INTO seasons VALUES($1,1,true)`, id)
	addRefreshEpisode(t, pool, id, 1, 1, 101, nil)
	video := writeScanFile(t, root.Path, "Show/Show - S01E01.mkv")
	manager := startScanManager(t, pool, lib)
	requestScan(t, manager, lib.scanJob)
	old := scanEpisodeFile(t, pool, 101)
	if old == nil {
		t.Fatal("missing initial catalog file")
	}
	preview, err := lib.PreviewRemoveSeason(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := lib.BeginPublication(ctx, root.ID, "Show")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := operation.Discard(ctx); err != nil {
			t.Error(err)
		}
	}()
	if err = lib.RemoveSeason(ctx, id, 1, preview.Token); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("season removal: %v", err)
	}
	if err = lib.DeleteTitle(ctx, MediaSeries, id, path); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("title removal: %v", err)
	}
	if err = lib.DeleteRootFolder(ctx, root.ID); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("root removal: %v", err)
	}
	if err = os.Remove(video); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, lib.scanJob)
	if got := scanEpisodeFile(t, pool, 101); got == nil || *got != *old {
		t.Fatal("scan pruned a file temporarily absent during publication")
	}
	if err = os.Rename(path, filepath.Join(root.Path, "Moved {tmdb-1}")); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, lib.scanJob)
	var current string
	if err := pool.QueryRow(ctx, `SELECT path FROM series WHERE id=$1`, id).Scan(&current); err != nil || current != path {
		t.Fatalf("scan moved a reserved title to %q: %v", current, err)
	}
	if got := scanEpisodeFile(t, pool, 101); got == nil || *got != *old {
		t.Fatal("scan pruned missing reserved title")
	}
}

func TestPublicationRecoveryRetainsUnmountedFilesAndOneIssue(t *testing.T) {
	fixture := newPubFixture(t)
	ctx := t.Context()
	moved := filepath.Join(t.TempDir(), "mounted")
	if err := os.Rename(fixture.root.Path, moved); err != nil {
		t.Fatal(err)
	}
	fixture.operation.closeStage()
	var issueID int32
	for _, wrongMount := range []bool{false, true} {
		if wrongMount {
			if err := os.Mkdir(fixture.root.Path, 0o700); err != nil {
				t.Fatal(err)
			}
			writeScanFile(t, fixture.root.Path, "Film/another.mp4")
			writeScanFile(t, fixture.root.Path, ".armadarr/1/stage/unrelated")
		}
		if err := fixture.lib.RecoverPublications(ctx); err != nil {
			t.Fatal(err)
		}
		assertJournalCount(t, fixture.lib, 1)
		issues, err := fixture.lib.taskStore.ListIssues(ctx, true)
		if err != nil || len(issues) != 1 || issues[0].Subject != fixture.root.Path || issues[0].Reason != "root_folder_unavailable" || issues[0].Source != "library.scan" || issues[0].Scope != fmt.Sprint(fixture.root.ID) {
			t.Fatalf("mount issues = %+v %v", issues, err)
		}
		if issueID != 0 && issueID != issues[0].ID {
			t.Fatal("recovery restarted the mount issue")
		}
		issueID = issues[0].ID
	}
	manager := startScanManager(t, fixture.lib.store.pool, fixture.lib)
	requestScan(t, manager, fixture.lib.scanJob)
	checkScanIssues(t, fixture.lib.taskStore, fixture.root, map[string]string{"": "root_folder_unavailable"})
	if _, err := os.Stat(filepath.Join(fixture.root.Path, ".armadarr/1/stage/unrelated")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fixture.root.Path, filepath.Join(t.TempDir(), "replacement")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, fixture.root.Path); err != nil {
		t.Fatal(err)
	}
	if err := fixture.lib.RecoverPublications(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, false)
	checkScanIssues(t, fixture.lib.taskStore, fixture.root, map[string]string{})
}

func TestPublicationDoesNotEraseUnownedBackupCollision(t *testing.T) {
	fixture := newPubFixture(t)
	work, err := os.OpenRoot(filepath.Dir(fixture.operation.Stage().Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer work.Close()
	if err = work.WriteFile("backup-0", []byte("not a journal backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = fixture.operation.Finish(t.Context(), fixture.recheck, func(pgx.Tx) error { t.Fatal("catalog callback after a backup collision"); return nil })
	if !errors.Is(err, os.ErrExist) {
		t.Fatalf("backup collision: %v", err)
	}
	data, err := work.ReadFile("backup-0")
	if err != nil || string(data) != "not a journal backup" {
		t.Fatalf("unrelated backup name = %q, %v", data, err)
	}
	assertJournalCount(t, fixture.lib, 1)
	if err := work.Remove("backup-0"); err != nil {
		t.Fatal(err)
	}
	if err = fixture.lib.RecoverPublications(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, false)
}
