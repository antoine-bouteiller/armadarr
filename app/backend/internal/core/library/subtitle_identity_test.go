package library

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCatalogReadsSubtitleIdentityAndAttribution(t *testing.T) {
	pool := newPool(t)
	catalog, movie, path := seedSubtitleIdentityMovie(t, pool)
	exec(t, pool, `UPDATE subtitle_files SET origin='provider', provider='gestdown', provider_subtitle_id='upstream-7',
		verdict='inconclusive', device='-9223372036854775808', inode='-1' WHERE path=$1`, path)

	detail, err := catalog.GetMovie(t.Context(), movie)
	if err != nil || detail.File == nil || len(detail.File.Subtitles) != 1 {
		t.Fatalf("movie detail = %+v, %v", detail, err)
	}
	if want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC); !detail.File.AddedAt.Equal(want) {
		t.Errorf("media added at = %v, want %v", detail.File.AddedAt, want)
	}
	subtitle := detail.File.Subtitles[0]
	if subtitle.Device == nil || *subtitle.Device != 1<<63 || subtitle.Inode == nil || *subtitle.Inode != math.MaxUint64 {
		t.Errorf("subtitle identity lost unsigned bits: device %v, inode %v", subtitle.Device, subtitle.Inode)
	}
	if subtitle.Origin != "provider" || subtitle.Provider != "gestdown" || subtitle.ProviderSubtitleID != "upstream-7" || subtitle.Verdict != "inconclusive" {
		t.Errorf("subtitle attribution = %+v", subtitle)
	}
	if subtitle.Generation != nil {
		t.Errorf("generation exposed an occupant with a different identity: %+v", subtitle.Generation)
	}
}

func TestCatalogOmitsGenerationWhenSubtitleIsReplacedAfterRead(t *testing.T) {
	pool := newPool(t)
	catalog, movie, path := seedSubtitleIdentityMovie(t, pool)
	manager := startScanManager(t, pool, catalog)
	requestScan(t, manager, catalog.scanJob)
	exec(t, pool, `UPDATE subtitle_files SET verdict='inconclusive' WHERE path=$1`, path)

	original := subtitleIdentityOnDisk(t, path)
	card := readMovieSubtitle(t, catalog, movie)
	if card.Generation == nil || *card.Generation != original {
		t.Fatalf("matching subtitle generation = %+v, want full disk identity %+v", card.Generation, original)
	}

	config := pool.Config()
	var replacement FileIdentity
	config.ConnConfig.Tracer = &subtitleSnapshotTracer{after: func() {
		// The in-flight read keeps the old row in its snapshot but stats the new file.
		replaceSubtitleWithSameStat(t, path)
		replacement = subtitleIdentityOnDisk(t, path)
		exec(t, pool, `UPDATE subtitle_files SET inode=$1 WHERE id=$2`,
			int64(replacement.Inode), card.ID) //nolint:gosec // preserve the unsigned bit pattern in bigint
	}}
	readPool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(readPool.Close)
	reader := New(NewStore(readPool), Dependencies{})
	stale := readMovieSubtitle(t, reader, movie)
	if replacement == (FileIdentity{}) {
		t.Fatal("replacement did not run after the catalog snapshot was established")
	}
	if replacement.Inode == original.Inode || replacement.Device != original.Device || replacement.SizeBytes != original.SizeBytes || replacement.MTimeNS != original.MTimeNS {
		t.Fatalf("fixture did not replace only the inode: old %+v, new %+v", original, replacement)
	}
	if stale.ID != card.ID || stale.Verdict != "inconclusive" || stale.Inode == nil || *stale.Inode != original.Inode || stale.Generation != nil {
		t.Fatalf("read returned the wrong row or attached a generation to stale metadata: %+v", stale)
	}
	fresh := readMovieSubtitle(t, catalog, movie)
	if fresh.ID != card.ID || fresh.Generation == nil || *fresh.Generation != replacement {
		t.Fatalf("fresh read did not attach the replacement generation: %+v, want %+v", fresh, replacement)
	}
}

func readMovieSubtitle(t *testing.T, catalog *Library, movie int32) SubtitleFile {
	t.Helper()
	detail, err := catalog.GetMovie(t.Context(), movie)
	if err != nil || detail.File == nil || len(detail.File.Subtitles) != 1 {
		t.Fatalf("movie detail = %+v, %v", detail, err)
	}
	return detail.File.Subtitles[0]
}

type subtitleSnapshotTracer struct{ after func() }

func (*subtitleSnapshotTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (tracer *subtitleSnapshotTracer) TraceQueryEnd(_ context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	// BEGIN alone does not establish the snapshot; the first successful read does.
	if tracer.after != nil && data.Err == nil && data.CommandTag.Select() && conn.PgConn().TxStatus() == 'T' {
		after := tracer.after
		tracer.after = nil
		after()
	}
}
