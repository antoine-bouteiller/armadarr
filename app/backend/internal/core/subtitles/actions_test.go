package subtitles

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

const text = "1\n00:00:00,000 --> 00:00:01,000\nHello\n\n"

func (suite *fixture) sidecar(t *testing.T, file library.MediaFile, language, verdict, body string) library.SubtitleFile {
	t.Helper()
	path := strings.TrimSuffix(file.Path, filepath.Ext(file.Path)) + "." + language + ".srt"
	info := writeFile(t, path, body)
	identity := library.IdentifyFile(info)
	id := suite.insert(t, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,device,inode,verdict,added_at)
 VALUES ($1,$2,$3,false,false,'external',$4,$5,$6,$7,NULLIF($8,'')::subtitle_verdict,now())`, file.ID, path, language, info.Size(), info.ModTime(), identity.Device, identity.Inode, verdict)
	return library.SubtitleFile{ID: id, Path: path, Generation: &identity}
}

func (suite *fixture) providerRow(t *testing.T, sub library.SubtitleFile) {
	t.Helper()
	suite.exec(t, `UPDATE subtitle_files SET origin='provider',provider='opensubtitlescom',provider_subtitle_id='123' WHERE id=$1`, sub.ID)
}

func (suite *fixture) count(t *testing.T, query string, want int) {
	t.Helper()
	var got int
	if err := suite.pool.QueryRow(t.Context(), `SELECT count(*) FROM `+query).Scan(&got); err != nil || got != want {
		t.Fatalf("count %s: %d, %v; want %d", query, got, err, want)
	}
}

func replace(t *testing.T, path, body string, mtime int64) {
	t.Helper()
	writeFile(t, path+".new", body)
	stamp := time.Unix(0, mtime)
	if err := os.Chtimes(path+".new", stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}

func diskIdentity(t *testing.T, path string) library.FileIdentity {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return library.IdentifyFile(info)
}

func replaceSameStat(t *testing.T, path, body string) library.FileIdentity {
	t.Helper()
	before := diskIdentity(t, path)
	replace(t, path, body, before.MTimeNS)
	after := diskIdentity(t, path)
	if after.Inode == before.Inode || after.Device != before.Device || after.SizeBytes != before.SizeBytes || after.MTimeNS != before.MTimeNS {
		t.Fatalf("expected only the inode to change at %s: before %+v, after %+v", path, before, after)
	}
	return after
}

func (suite *fixture) assertSidecarCatalogState(t *testing.T, id int32, want library.FileIdentity, verdict string) {
	t.Helper()
	var matches *bool
	const query = `SELECT device=$2 AND inode=$3 AND size_bytes=$4 AND modified_at=$5 AND coalesce(verdict::text,'')=$6 FROM subtitle_files WHERE id=$1`
	err := suite.pool.QueryRow(t.Context(), query, id, int64(want.Device), int64(want.Inode), //nolint:gosec // Compare the signed bigint bit patterns.
		want.SizeBytes, time.Unix(0, want.MTimeNS).Truncate(time.Microsecond), verdict).Scan(&matches)
	if err != nil || matches == nil || !*matches {
		t.Fatalf("sidecar %d does not have catalog identity %+v and verdict %q: %v", id, want, verdict, err)
	}
}

func TestReviewRequiresDisplayedGenerationAndRejectsProviderOnce(t *testing.T) {
	suite := newFixture(t)
	ctx := t.Context()
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "inconclusive", text)
	suite.providerRow(t, sub)
	suite.runJob(t)
	before := suite.stored(t)
	if len(before) != 1 || before[0].Subject != sub.Path || before[0].Reason != "unverified_subtitle" {
		t.Fatalf("unverified: %+v", before)
	}
	replacement := strings.Replace(text, "Hello", "Other", 1)
	current := replaceSameStat(t, sub.Path, replacement)
	if err := suite.Review(ctx, sub.ID, *sub.Generation, true); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("old confirmation with stale catalog row: %v", err)
	}
	if err := suite.Review(ctx, sub.ID, current, true); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("current generation with stale catalog row: %v", err)
	}
	if content, err := os.ReadFile(sub.Path); err != nil || string(content) != replacement {
		t.Fatalf("replacement not preserved: %q %v", content, err)
	}
	suite.assertSidecarCatalogState(t, sub.ID, *sub.Generation, "inconclusive")
	suite.count(t, "history", 0)
	suite.count(t, "subtitle_blocklist", 0)
	if issues := suite.stored(t); !reflect.DeepEqual(issues, before) {
		t.Fatalf("stale review changed issues: %+v", issues)
	}
	suite.exec(t, `UPDATE subtitle_files SET inode=$1`, current.Inode)
	if err := suite.Review(ctx, sub.ID, *sub.Generation, true); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("old confirmation with refreshed catalog row: %v", err)
	}
	if err := suite.Review(ctx, sub.ID, current, false); err != nil {
		t.Fatal(err)
	}
	if err := suite.Review(ctx, sub.ID, current, true); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("already reviewed: %v", err)
	}
	suite.count(t, `subtitle_files WHERE verdict='invalid'`, 1)
	suite.count(t, `subtitle_blocklist WHERE provider_subtitle_id='123' AND title='Film.en.srt'`, 1)
	suite.count(t, `history WHERE event='subtitle_blocklisted' AND data::jsonb->>'reason'='rejected'`, 1)
	suite.count(t, "issues", 0)
	suite.assertMissing(t, file, "en")
}

func (suite *fixture) countMissing(t *testing.T, want int) {
	t.Helper()
	missing, err := suite.ListMissing(t.Context())
	got := 0
	for _, file := range missing {
		got += len(file.Languages)
	}
	if err != nil || got != want {
		t.Fatalf("missing wants = %d, %v; want %d", got, err, want)
	}
}

func (suite *fixture) assertMissing(t *testing.T, file library.MediaFile, languages ...string) {
	t.Helper()
	missing, err := suite.ListMissing(t.Context())
	if err != nil || len(missing) != 1 || missing[0].MediaFileID != file.ID || !slices.Equal(missing[0].Languages, languages) {
		t.Fatalf("missing: %+v %v", missing, err)
	}
}

func (suite *fixture) rejectCommit(t *testing.T) {
	t.Helper()
	suite.exec(t, `CREATE TABLE reject_history (id integer PRIMARY KEY); ALTER TABLE history ADD CONSTRAINT reject_install FOREIGN KEY (id) REFERENCES reject_history DEFERRABLE INITIALLY DEFERRED`)
}

func TestDeleteRestoresOnCommitFailureAndRejectsOldConfirmation(t *testing.T) {
	suite := newFixture(t)
	ctx := t.Context()
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "passed", text)
	suite.rejectCommit(t)
	if err := suite.Delete(ctx, sub.ID, *sub.Generation); err == nil || !strings.Contains(err.Error(), "reject_install") {
		t.Fatalf("expected commit failure: %v", err)
	}
	if content, err := os.ReadFile(sub.Path); err != nil || string(content) != text {
		t.Fatalf("restored: %q %v", content, err)
	}
	suite.count(t, "history", 0)
	suite.count(t, "subtitle_files", 1)
	suite.count(t, "file_publications", 0)
	suite.exec(t, `ALTER TABLE history DROP CONSTRAINT reject_install`)
	replacement := strings.Replace(text, "Hello", "Other", 1)
	current := replaceSameStat(t, sub.Path, replacement)
	if err := suite.Delete(ctx, sub.ID, *sub.Generation); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("old confirmation with stale catalog row: %v", err)
	}
	if err := suite.Delete(ctx, sub.ID, current); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("current generation with stale catalog row: %v", err)
	}
	if content, err := os.ReadFile(sub.Path); err != nil || string(content) != replacement {
		t.Fatalf("replacement not preserved: %q %v", content, err)
	}
	suite.assertSidecarCatalogState(t, sub.ID, *sub.Generation, "passed")
	suite.count(t, "history", 0)
	suite.count(t, "issues", 0)
	suite.exec(t, `UPDATE subtitle_files SET inode=$1`, current.Inode)
	if err := suite.Delete(ctx, sub.ID, *sub.Generation); !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatalf("old confirmation with refreshed catalog row: %v", err)
	}
	if err := suite.Delete(ctx, sub.ID, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(sub.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted: %v", err)
	}
	suite.count(t, `history WHERE event='subtitle_deleted' AND source_title='Film.en.srt'`, 1)
	suite.count(t, "subtitle_files", 0)
	suite.count(t, "issues", 0)
	suite.assertMissing(t, file, "en")
}
