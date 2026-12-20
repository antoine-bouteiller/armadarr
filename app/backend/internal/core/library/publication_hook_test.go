package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestMovieImportAndTranscodePublishCommittedFiles(t *testing.T) {
	ctx, pool := t.Context(), newPool(t)
	var catalog *Library
	var notifications [][]TitleFiles
	catalog = New(NewStore(pool), Dependencies{Published: func() {
		if !catalog.mu.TryLock() {
			t.Error("publication hook called under the catalog lock")
			return
		}
		catalog.mu.Unlock()
		titles, err := catalog.ListTitleFiles(ctx)
		if err != nil {
			t.Error(err)
		}
		notifications = append(notifications, titles)
	}})
	root := scanRootForTest(t, catalog, MediaMovie)
	titlePath := filepath.Join(root.Path, "Film")
	if err := os.Mkdir(titlePath, 0o700); err != nil {
		t.Fatal(err)
	}
	movie := insertMovie(t, pool, insertProfile(t, pool, "movie", "Movie"), 1, titlePath)
	publication, err := catalog.BeginImport(ctx, MediaMovie, titlePath)
	if err != nil {
		t.Fatal(err)
	}
	writeStage := func(publication *Publication, name, contents string, modified time.Time) {
		t.Helper()
		if err := publication.Stage().WriteFile(name, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := publication.Stage().Chtimes(name, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	checkNotification := func(count int, name, contents string, modified time.Time) TitleFile {
		t.Helper()
		if len(notifications) != count {
			t.Fatalf("hook calls = %d, want %d", len(notifications), count)
		}
		observed := notifications[count-1]
		if len(observed) != 1 || observed[0].ID != movie || len(observed[0].Files) != 1 {
			t.Fatalf("hook did not see the committed movie file: %+v", observed)
		}
		file := observed[0].Files[0]
		if file.Path != filepath.Join(titlePath, name) || file.SizeBytes != int64(len(contents)) || !file.ModifiedAt.Equal(modified) {
			t.Fatalf("hook saw stale file: %+v, want %s, size %d, modified %v", file, name, len(contents), modified)
		}
		return file
	}

	const mkv, mp4, sidecar = "film.mkv", "film.mp4", "film.en.srt"
	const imported = "imported video"
	modified := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	writeStage(publication, mkv, imported, modified)
	release := ImportRelease{MovieID: movie, TitlePath: titlePath, Stages: []string{mkv}, File: MediaFile{
		Path: filepath.Join(titlePath, mkv), Quality: "Unknown", QualityRevision: 1,
		Snapshot: &ffprobe.Snapshot{Container: "matroska"},
	}}
	if err := publication.Finish(ctx, func() (PublicationPlan, error) { return publication.PlanImport(&release, nil) }, func(tx pgx.Tx) error {
		return publication.WriteImport(ctx, tx, &release)
	}); err != nil {
		t.Fatal(err)
	}
	original := checkNotification(1, mkv, imported, modified)
	if original.AddedAt.IsZero() || !original.SidecarAddedAt.IsZero() {
		t.Fatalf("imported file timestamps: %+v", original)
	}

	transcode := func(video string, modified time.Time, sidecars []string) {
		t.Helper()
		candidates, err := catalog.TranscodeCandidates(ctx)
		if err != nil || len(candidates) != 1 || candidates[0].ID != original.ID {
			t.Fatalf("transcode candidates = %+v, %v", candidates, err)
		}
		candidate := candidates[0]
		publication, err := catalog.BeginPublication(ctx, root.ID, candidate.TitleDir())
		if err != nil {
			t.Fatal(err)
		}
		writeStage(publication, mp4, video, modified)
		for _, name := range sidecars {
			writeStage(publication, name, "subtitle", modified)
		}
		if err := publication.FinishTranscode(ctx, candidate, mp4, ffprobe.Snapshot{Container: "mp4"}, sidecars); err != nil {
			t.Fatal(err)
		}
	}
	const moved = "new MP4"
	transcode(moved, modified.Add(time.Minute), []string{sidecar})
	converted := checkNotification(2, mp4, moved, modified.Add(time.Minute))
	if converted.ID != original.ID || !converted.AddedAt.Equal(original.AddedAt) || converted.SidecarAddedAt.IsZero() {
		t.Fatalf("transcode lost file identity or sidecar addition: before %+v, after %+v", original, converted)
	}
	const rewritten = "rewritten MP4 at the same path"
	transcode(rewritten, modified.Add(2*time.Minute), nil)
	updated := checkNotification(3, mp4, rewritten, modified.Add(2*time.Minute))
	if updated.ID != converted.ID || !updated.AddedAt.Equal(converted.AddedAt) || !updated.SidecarAddedAt.Equal(converted.SidecarAddedAt) {
		t.Fatalf("same-path transcode lost file identity or sidecar addition: before %+v, after %+v", converted, updated)
	}
}

func TestPublicationNotifiesAfterCommittedRecoveryError(t *testing.T) {
	fixture := newPubFixture(t)
	var sizes []int
	fixture.lib.published = func() {
		var size int
		if err := fixture.lib.store.pool.QueryRow(t.Context(), `SELECT size_bytes FROM media_files WHERE movie_id=$1`, fixture.movie).Scan(&size); err != nil {
			t.Error(err)
		}
		sizes = append(sizes, size)
	}
	blocker := filepath.Join(filepath.Dir(fixture.operation.Stage().Name()), "unowned")
	err := fixture.operation.Finish(t.Context(), fixture.recheck, func(tx pgx.Tx) error {
		if err := fixture.catalog(t, tx); err != nil {
			return err
		}
		// Leave an unexpected entry in the work directory so that committed cleanup fails.
		return os.WriteFile(blocker, []byte("not owned by the journal"), 0o600)
	})
	var conflict *publicationConflict
	if !errors.As(err, &conflict) {
		t.Fatalf("finish = %v, want recovery conflict", err)
	}
	assertJournalCount(t, fixture.lib, 1)
	if len(sizes) != 1 || sizes[0] != 17 {
		t.Fatalf("hook saw sizes %v, want one call with the committed size 17", sizes)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err := fixture.lib.RecoverPublications(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertRelease(t, true)
	if len(sizes) != 1 {
		t.Fatalf("recovery sent another publication notification: %v", sizes)
	}
}
