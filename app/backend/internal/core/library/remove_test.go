package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestRemovalClearsBothSubtitleScopes(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	catalog := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, catalog, MediaMovie)
	profile := insertProfile(t, pool, "movie", "Movies")
	for i, name := range []string{"First", "Second"} {
		path := filepath.Join(root.Path, name)
		writeScanFile(t, path, "Film.mkv")
		id := insertMovie(t, pool, profile, int32(i+1), path)
		scope := refreshTitleID{kind: MediaMovie, id: id}.scope()
		exec(t, pool, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at) VALUES
			('subtitles.search',$1,'video','missing_subtitle','{}',now()),
			('subtitles.check',$1,'sidecar','unverified_subtitle','{}',now())`, scope)
		var err error
		if i == 0 {
			err = catalog.DeleteTitle(ctx, MediaMovie, id, path)
		} else {
			err = catalog.DeleteRootFolder(ctx, root.ID)
		}
		if err != nil {
			t.Fatal(err)
		}
		if issues, err := catalog.taskStore.ListIssues(ctx, true); err != nil || len(issues) != 0 {
			t.Fatalf("after removing %s: %+v, %v", name, issues, err)
		}
	}
}

func TestDeleteTitleConfirmsPathAndNeverFollowsLinks(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	metadata := &scanMetadata{movies: map[int]MovieMetadata{1: scanMovie("Movie")}}
	catalog := New(NewStore(pool), Dependencies{Metadata: metadata, Prober: probeFunc(goodScanProbe)})
	root := scanRootForTest(t, catalog, MediaMovie)
	outside := t.TempDir()
	protected := writeScanFile(t, outside, "outside.mkv")
	path := filepath.Join(root.Path, "Movie {tmdb-1}")
	video := writeScanFile(t, root.Path, "Movie {tmdb-1}/Film.mkv")
	id := insertMovie(t, pool, profile, 1, path)
	if err := os.Symlink(outside, filepath.Join(path, "External")); err != nil {
		t.Fatal(err)
	}
	if err := catalog.DeleteTitle(ctx, MediaMovie, id, root.Path); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("wrong path: %v", err)
	}
	if _, err := os.Stat(video); err != nil {
		t.Fatalf("stale confirmation removed a file: %v", err)
	}
	if err := catalog.DeleteTitle(ctx, MediaMovie, id, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("title folder still exists: %v", err)
	}
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	if folders, err := catalog.ListRootFolders(ctx); err != nil || len(folders) != 1 || folders[0].TitleCount != 0 || len(metadata.calls) != 0 {
		t.Fatalf("scan re-added deleted title: %+v, %v, calls %v", folders, err, metadata.calls)
	}
	if err := catalog.DeleteTitle(ctx, MediaMovie, id, path); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted title lookup: %v", err)
	}

	link := filepath.Join(root.Path, "Link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	linkID := insertMovie(t, pool, profile, 2, link)
	missing := filepath.Join(root.Path, "Missing")
	missingID := insertMovie(t, pool, profile, 3, missing)
	if err := catalog.DeleteTitle(ctx, MediaMovie, linkID, link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("title symlink still exists: %v", err)
	}
	marker := writeScanFile(t, root.Path, "keep-root-available.txt")
	if err := catalog.DeleteTitle(ctx, MediaMovie, missingID, missing); err != nil {
		t.Fatalf("absent directory did not count as removed: %v", err)
	}
	for _, path := range []string{protected, marker} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("deletion affected unrelated file %q: %v", path, err)
		}
	}
	if folders, err := catalog.ListRootFolders(ctx); err != nil || len(folders) != 1 || folders[0].TitleCount != 0 {
		t.Fatalf("deleted title remains: %+v, %v", folders, err)
	}
}

func TestDeleteTitleRejectsNonDirectPathAndReplacedRoot(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	catalog := New(NewStore(pool), Dependencies{})
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeScanFile(t, base, "root/Nested/Title/Film.mkv")
	root, err := catalog.AddRootFolder(ctx, MediaMovie, filepath.Join(base, "root"))
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root.Path, "Nested", "Title")
	badID := insertMovie(t, pool, profile, 1, bad)
	if err := catalog.DeleteTitle(ctx, MediaMovie, badID, bad); !errors.Is(err, ErrFailedPrecondition) {
		t.Fatalf("non-direct title: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bad, "Film.mkv")); err != nil {
		t.Fatal(err)
	}
	replacement := writeScanFile(t, root.Path, "UnexpectedFile")
	replacementID := insertMovie(t, pool, profile, 3, replacement)
	if err := catalog.DeleteTitle(ctx, MediaMovie, replacementID, replacement); err == nil {
		t.Fatal("deleted a regular file that replaced a title folder")
	}
	if _, err := os.Stat(replacement); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	protected := writeScanFile(t, outside, "Title/Film.mkv")
	if err := os.Rename(root.Path, filepath.Join(base, "old-root")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, root.Path); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root.Path, "Title")
	id := insertMovie(t, pool, profile, 2, path)
	if err := catalog.DeleteTitle(ctx, MediaMovie, id, path); err == nil {
		t.Fatal("accepted a replacement root symlink")
	}
	if _, err := os.Stat(protected); err != nil {
		t.Fatal(err)
	}
	if rows, err := catalog.ListRootFolders(ctx); err != nil || len(rows) != 1 || rows[0].TitleCount != 2 {
		t.Fatalf("failed deletion lost the title: %+v, %v", rows, err)
	}
}

func TestDeleteTitlePreservesCatalogWhenRootLooksUnmounted(t *testing.T) {
	ctx := t.Context()
	pool := newPool(t)
	profile := insertProfile(t, pool, "movie", "Movies")
	catalog := New(NewStore(pool), Dependencies{})
	base := t.TempDir()
	writeScanFile(t, base, "root/Film/Film.mkv")
	root, err := catalog.AddRootFolder(ctx, MediaMovie, filepath.Join(base, "root"))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root.Path, "Film")
	id := insertMovie(t, pool, profile, 1, folder)
	exec(t, pool, `INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES ($1,$2,7,now(),'Unknown',1,now())`, id, filepath.Join(folder, "Film.mkv"))
	fileID := movieFileID(t, pool, id)
	detached := filepath.Join(base, "detached")
	if err := os.Rename(root.Path, detached); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := catalog.DeleteTitle(ctx, MediaMovie, id, folder); err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidArgument) || errors.Is(err, ErrFailedPrecondition) {
		t.Errorf("empty registered root should fail with an internal error: %v", err)
	}
	if film, err := catalog.GetMovie(ctx, id); err != nil || film.File == nil || film.File.ID != fileID {
		t.Errorf("title or file row lost: %+v, %v", film, err)
	}
	if _, err := os.Stat(filepath.Join(detached, "Film", "Film.mkv")); err != nil {
		t.Fatal(err)
	}
}
