package library

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func TestScanBackfillsUpgradedSubtitleAndResetsChangedIdentity(t *testing.T) {
	pool, err := database.Open(t.Context(), dbtest.NewUnmigrated(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../database/migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), 23); err != nil {
		t.Fatal(err)
	}
	catalog, movie, path := seedSubtitleIdentityMovie(t, pool)
	if err := database.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	original := subtitleIdentityOnDisk(t, path)
	before := readMovieSubtitle(t, catalog, movie)
	if before.Device != nil || before.Inode != nil || before.Generation != nil || before.MatchesIdentity(original) {
		t.Fatalf("upgraded subtitle exposed an identity before backfill: %+v", before)
	}

	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	assertScannedSubtitle(t, pool, path, original, "external", "")
	backfilled := readMovieSubtitle(t, catalog, movie)
	if !backfilled.MatchesIdentity(original) || backfilled.Generation == nil || *backfilled.Generation != original {
		t.Fatalf("backfilled subtitle generation = %+v, want %+v", backfilled.Generation, original)
	}

	// Simulate a remount, with only the device number differing.
	exec(t, pool, `UPDATE subtitle_files SET device=device # 1, verdict='invalid' WHERE path=$1`, path)
	remounted := readMovieSubtitle(t, catalog, movie)
	if remounted.MatchesIdentity(original) || remounted.Generation != nil {
		t.Fatalf("remounted subtitle matched its previous identity or exposed a generation: %+v", remounted)
	}
	requestScan(t, manager, catalog.scanJob)
	assertScannedSubtitle(t, pool, path, original, "external", "")

	exec(t, pool, `UPDATE subtitle_files SET origin='provider',provider='opensubtitlescom',
		provider_subtitle_id='42',verdict='invalid' WHERE path=$1`, path)
	requestScan(t, manager, catalog.scanJob)
	assertScannedSubtitle(t, pool, path, original, "provider", "invalid")

	replaceSubtitleWithSameStat(t, path)
	replacement := subtitleIdentityOnDisk(t, path)
	if replacement.Inode == original.Inode || replacement.SizeBytes != original.SizeBytes || replacement.MTimeNS != original.MTimeNS {
		t.Fatalf("fixture did not replace only the inode: old %+v, new %+v", original, replacement)
	}
	requestScan(t, manager, catalog.scanJob)
	assertScannedSubtitle(t, pool, path, replacement, "external", "")

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	requestScan(t, manager, catalog.scanJob)
	detail, err := catalog.GetMovie(t.Context(), movie)
	if err != nil || detail.File == nil || len(detail.File.Subtitles) != 0 {
		t.Fatalf("last sidecar still present after video-only scan: %+v, %v", detail.File, err)
	}
}

func seedSubtitleIdentityMovie(t *testing.T, pool *pgxpool.Pool) (*Library, int32, string) {
	t.Helper()
	catalog := New(NewStore(pool), Dependencies{Prober: probeFunc(goodScanProbe), TaskStore: tasks.NewStore(pool)})
	root := scanRootForTest(t, catalog, MediaMovie)
	const folder = "Film {tmdb-1}"
	video := writeScanFile(t, root.Path, folder+"/Film.mkv")
	path := writeScanFile(t, root.Path, folder+"/Film.en.srt")
	stamp := time.Unix(1700000000, 123456789)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	movie := insertMovie(t, pool, insertProfile(t, pool, "movie", "HD"), 1, filepath.Dir(video))
	videoIdentity := subtitleIdentityOnDisk(t, video)
	exec(t, pool, `INSERT INTO media_files (movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES ($1,$2,$3,$4,'DVD',1,'2026-01-02 03:04:05+00')`, movie, video, videoIdentity.SizeBytes, time.Unix(0, videoIdentity.MTimeNS).Truncate(time.Microsecond))
	sidecar := subtitleIdentityOnDisk(t, path)
	exec(t, pool, `INSERT INTO subtitle_files (media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at)
		SELECT id,$2,'en',false,false,'external',$3,$4,now() FROM media_files WHERE movie_id=$1`, movie, path, sidecar.SizeBytes, time.Unix(0, sidecar.MTimeNS).Truncate(time.Microsecond))
	return catalog, movie, path
}

func subtitleIdentityOnDisk(t *testing.T, path string) FileIdentity {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return IdentifyFile(info)
}

func replaceSubtitleWithSameStat(t *testing.T, path string) {
	t.Helper()
	old := subtitleIdentityOnDisk(t, path)
	tmp := filepath.Join(filepath.Dir(path), ".replacement")
	if err := os.WriteFile(tmp, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(0, old.MTimeNS)
	if err := os.Chtimes(tmp, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func assertScannedSubtitle(t *testing.T, pool *pgxpool.Pool, path string, identity FileIdentity, origin, verdict string) {
	t.Helper()
	const query = `SELECT id=1 AND device=$2 AND inode=$3 AND size_bytes=$4 AND modified_at=$5
		AND origin::text=$6 AND coalesce(verdict::text,'')=$7
		AND CASE WHEN $6='provider' THEN provider='opensubtitlescom' AND provider_subtitle_id='42'
		ELSE provider IS NULL AND provider_subtitle_id IS NULL END FROM subtitle_files WHERE path=$1`
	var correct *bool
	// Signed bigint stores the original unsigned bit pattern.
	if err := pool.QueryRow(t.Context(), query, path, int64(identity.Device), int64(identity.Inode), //nolint:gosec // bit pattern conversion
		identity.SizeBytes, time.Unix(0, identity.MTimeNS).Truncate(time.Microsecond), origin, verdict).Scan(&correct); err != nil || correct == nil || !*correct {
		t.Fatalf("subtitle at %s does not have identity %+v, origin %q and verdict %q (query error %v)", path, identity, origin, verdict, err)
	}
}
