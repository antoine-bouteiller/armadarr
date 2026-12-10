package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTranscodeDiscoveryUsesOnlyCurrentConfinedCatalogFiles(t *testing.T) {
	pool := newPool(t)
	catalog := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, catalog, MediaSeries)
	title := filepath.Join(root.Path, "Show")
	series := insertSeries(t, pool, insertProfile(t, pool, "series", "TV"), 1, title)
	const snapshot = `{"container":"matroska","tracks":[]}`
	// Non-microsecond mtime survives in the queued identity, not the catalog column.
	stamp := time.Unix(1700000000, 123456789)
	good := writeScanFile(t, title, "Season 01/good.mkv")
	save := func(path string, size int64, media any) {
		t.Helper()
		exec(t, pool, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info) VALUES($1,$2,$3,$4,'Unknown',1,now(),$5)`, series, path, size, stamp.Truncate(time.Microsecond), media)
	}
	setTime := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	setTime(good)
	save(good, 7, snapshot)
	for _, name := range []string{"missing.mkv", "changed.mkv", "undecided.mkv"} {
		path := filepath.Join(title, name)
		if name != "missing.mkv" {
			writeScanFile(t, title, name)
			setTime(path)
		}
		switch name {
		case "changed.mkv":
			save(path, 99, snapshot)
		case "undecided.mkv":
			save(path, 7, nil)
		default:
			save(path, 7, snapshot)
		}
	}
	outside := t.TempDir()
	target := writeScanFile(t, outside, "escape.mkv")
	setTime(target)
	if err := os.Symlink(outside, filepath.Join(title, "linked")); err != nil {
		t.Fatal(err)
	}
	save(filepath.Join(title, "linked/escape.mkv"), 7, snapshot)
	got, err := catalog.TranscodeCandidates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != good || got[0].Identity.MTimeNS != stamp.UnixNano() || got[0].Original != "en" || got[0].RootID != root.ID {
		t.Fatalf("candidates = %+v", got)
	}
}

func TestOpenTranscodeSourceRejectsSupersededIdentityAndLanguageRules(t *testing.T) {
	pool := newPool(t)
	catalog := New(NewStore(pool), Dependencies{})
	root := scanRootForTest(t, catalog, MediaMovie)
	path := writeScanFile(t, root.Path, "Film/film.mkv")
	movie := insertMovie(t, pool, insertProfile(t, pool, "movie", "Movies"), 1, filepath.Dir(path))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info) VALUES($1,$2,$3,$4,'Unknown',1,now(),'{}')`, movie, path, info.Size(), info.ModTime().Truncate(time.Microsecond))
	files, err := catalog.TranscodeCandidates(t.Context())
	if err != nil || len(files) != 1 {
		t.Fatalf("candidates=%v err=%v", files, err)
	}
	candidate := files[0]
	file, err := catalog.OpenTranscodeSource(t.Context(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if f, err := catalog.OpenTranscodeSource(t.Context(), candidate); err == nil {
			_ = f.Close()
			t.Fatal("opened superseded candidate")
		}
	}
	if err := catalog.UpdateLanguages(t.Context(), Languages{Native: "de", Foreign: "it"}); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := catalog.UpdateLanguages(t.Context(), candidate.Languages); err != nil {
		t.Fatal(err)
	}
	replacement := writeScanFile(t, root.Path, "Film/replacement")
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	reject()
}
