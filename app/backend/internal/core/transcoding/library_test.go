package transcoding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type libraryFixture struct {
	pool    *pgxpool.Pool
	catalog *library.Library
	store   *tasks.Store
	dir     string
	series  int32
}

func newLibraryFixture(t *testing.T) *libraryFixture {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	fixture := &libraryFixture{pool: pool, store: tasks.NewStore(pool)}
	fixture.catalog = library.New(library.NewStore(pool), library.Dependencies{TaskStore: fixture.store, Prober: ffprobe.New(executable(t, "ffprobe"))})
	root, err := fixture.catalog.AddRootFolder(t.Context(), library.MediaSeries, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	title := filepath.Join(root.Path, "Series")
	fixture.dir = filepath.Join(title, "Season 01")
	if err := os.MkdirAll(fixture.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	profile := fixture.id(t, `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES('series','TV',false,'[]','',0,0,0,'TV') RETURNING id`)
	fixture.series = fixture.id(t, `INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) VALUES(1,1,'Show','show','','en','en','continuing','standard',$1,true,$2,now()) RETURNING id`, title, profile)
	fixture.exec(t, `INSERT INTO seasons(series_id,season_number,selected) VALUES($1,1,true)`, fixture.series)
	return fixture
}

func (f *libraryFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *libraryFixture) id(t *testing.T, sql string, args ...any) int32 {
	t.Helper()
	var id int32
	if err := f.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *libraryFixture) add(t *testing.T, path string, snapshot *ffprobe.Snapshot) int32 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw *string
	if snapshot != nil {
		b, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		raw = &s
	}
	return f.id(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at,media_info) VALUES($1,$2,$3,$4,'Unknown',1,now(),$5) RETURNING id`, f.series, path, info.Size(), info.ModTime().Truncate(time.Microsecond), raw)
}

func (f *libraryFixture) pending(t *testing.T, id int32) bool {
	t.Helper()
	var pending bool
	if err := f.pool.QueryRow(t.Context(), `SELECT transcode_pending FROM media_files WHERE id=$1`, id).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	return pending
}

func libraryRun(t *testing.T, store *tasks.Store, register func(*tasks.Manager), name tasks.TaskName) {
	t.Helper()
	manager := tasks.NewManager(store)
	register(manager)
	if !manager.Request(name) {
		t.Fatalf("job %q is not registered", name)
	}
	before, err := manager.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for ctx.Err() == nil {
		statuses, err := manager.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range statuses {
			if s.Name == name && s.FinishedAt.After(before[i].FinishedAt) {
				if s.Failures != 0 {
					t.Fatalf("job failed: %+v", s.Failure)
				}
				return
			}
		}
		time.Sleep(time.Millisecond * 5)
	}
	t.Fatal("timeout waiting for ", name)
}

func (f *libraryFixture) issues(t *testing.T) map[string]tasks.StoredIssue {
	t.Helper()
	rows, err := f.store.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]tasks.StoredIssue{}
	for _, row := range rows {
		if row.Source != "transcoding.library" {
			continue
		}
		if _, ok := result[row.Scope]; ok {
			t.Fatalf("duplicate issues: %v", rows)
		}
		result[row.Scope] = row
	}
	return result
}

func TestDiscoveryReconcilesOnlyDecidedFileScopes(t *testing.T) {
	fixture := newLibraryFixture(t)
	conforming := ffprobe.Snapshot{Container: "mov,mp4,m4a,3gp,3g2,mj2", Tracks: []ffprobe.Track{{Kind: "video", Codec: "h264"}, {Kind: "audio", Codec: "aac", Language: "eng", Index: 1}}}
	invalid := ffprobe.Snapshot{}
	var ids []int32
	for i, s := range []*ffprobe.Snapshot{&conforming, &invalid, nil, &invalid, &invalid} {
		path := filepath.Join(fixture.dir, fmt.Sprintf("S01E0%d.mp4", i+1))
		write(t, path, "catalog observation")
		id := fixture.add(t, path, s)
		ids = append(ids, id)
		if err := fixture.store.Reporter("transcoding.library").Reconcile(t.Context(), fmt.Sprint(id), []tasks.Issue{{Subject: path, Reason: "transcode_failed", Params: map[string]string{"error": "earlier"}}}); err != nil {
			t.Fatal(err)
		}
	}
	fixture.exec(t, `DELETE FROM media_files WHERE id=$1`, ids[3])
	fixture.exec(t, `UPDATE media_files SET size_bytes=90 WHERE id=$1`, ids[4])
	job := NewLibraryJob(fixture.catalog, fixture.store, nil, nil)
	libraryRun(t, fixture.store, job.Register, "transcoding.library")
	issues := fixture.issues(t)
	if len(issues) != 3 || issues[fmt.Sprint(ids[1])].Params["error"] == "earlier" || issues[fmt.Sprint(ids[1])].Reason != "transcode_failed" || issues[fmt.Sprint(ids[2])].Params["error"] != "earlier" || issues[fmt.Sprint(ids[4])].Params["error"] != "earlier" {
		t.Fatalf("issues after discovery: %+v", issues)
	}
	// A Select error is final; an unprobed or changed observation stays undecided.
	for i, want := range map[int]bool{0: false, 1: false, 2: true, 4: true} {
		if got := fixture.pending(t, ids[i]); got != want {
			t.Errorf("file %d pending = %v; want %v", i+1, got, want)
		}
	}
}

func TestDiscoveryMarksADecidedFilePendingWhenLanguagesRequireARewrite(t *testing.T) {
	fixture := newLibraryFixture(t)
	path := filepath.Join(fixture.dir, "S01E01.mp4")
	write(t, path, "catalog observation")
	id := fixture.add(t, path, &ffprobe.Snapshot{Container: "mov,mp4,m4a,3gp,3g2,mj2", Tracks: []ffprobe.Track{
		{Kind: "video", Codec: "h264"}, {Kind: "audio", Codec: "aac", Language: "eng", Index: 1}, {Kind: "subtitle", Codec: "mov_text", Language: "fre", Index: 2},
	}})
	worker := NewWorker(t.Context())
	defer worker.Close()
	// The fixture bytes are not media, so the queued rewrite fails and leaves the file pending.
	job := NewLibraryJob(fixture.catalog, fixture.store, worker, preparer(t, executable(t, "ffmpeg")))
	libraryRun(t, fixture.store, job.Register, libraryTask)
	if fixture.pending(t, id) {
		t.Fatal("a conforming file stayed pending")
	}
	if err := fixture.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	libraryRun(t, fixture.store, job.Register, libraryTask)
	if !fixture.pending(t, id) {
		t.Fatal("a file with a French track to extract was not pending")
	}
}

// A FIFO barrier occupies the real worker before dequeue. No preparation or
// publication is simulated. Reaching the next barrier drains earlier tickets.
func libraryBarrier(t *testing.T, w *Worker) func() {
	t.Helper()
	started, resume := make(chan struct{}), make(chan struct{})
	ticket, err := w.Submit(Key{Source: t.TempDir()}, Job{Open: func(ctx context.Context) (*os.File, error) {
		close(started)
		select {
		case <-ctx.Done():
		case <-resume:
		}
		return nil, context.Canceled
	}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, started)
	return func() { close(resume); _ = ticket.Wait(t.Context()) }
}

func libraryProbe(t *testing.T, path string) *ffprobe.Snapshot {
	t.Helper()
	snap, err := ffprobe.New(executable(t, "ffprobe")).Probe(t.Context(), open(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return &snap
}

func libraryEncode(t *testing.T, path string, subs bool) {
	t.Helper()
	args := []string{"-f", "lavfi", "-i", "color=s=32x32:r=4:d=2", "-f", "lavfi", "-i", "sine=duration=2"}
	if subs {
		sub := filepath.Join(t.TempDir(), "cue.srt")
		write(t, sub, "1\n00:00:00,100 --> 00:00:01,900\nClearly audible!\n\n")
		args = append(args, "-i", sub, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:s", "srt", "-metadata:s:s:0", "language=eng", "-disposition:s:0", "forced+hearing_impaired")
	}
	encode(t, append(args, "-c:v", "mpeg4", "-c:a", "aac", "-metadata:s:a:0", "language=eng", path)...)
}

func libraryTool(t *testing.T, name, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	//nolint:gosec // The test invokes this executable inside its own private directory.
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script+"\nexec '"+executable(t, name)+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func logCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // Log file in this test's private temporary directory.
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

func (f *libraryFixture) scan(t *testing.T) {
	t.Helper()
	f.exec(t, `INSERT INTO task_runs(name,started_at,finished_at,failures) VALUES('library.refresh',now(),now(),0) ON CONFLICT(name) DO UPDATE SET finished_at=now()`)
	libraryRun(t, f.store, f.catalog.RegisterJobs, "library.scan")
}

func TestDailyNormalizationPreservesCatalogAcrossScan(t *testing.T) {
	fixture := newLibraryFixture(t)
	stem := filepath.Join(fixture.dir, "Show.S01E01E02")
	source, mp4 := stem+".mkv", stem+".mp4"
	libraryEncode(t, source, true)
	snapshot := libraryProbe(t, source)
	id := fixture.add(t, source, snapshot)
	fixture.exec(t, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,media_file_id) SELECT $1,1,n,n,'Episode','',$2 FROM generate_series(1,2) n`, fixture.series, id)
	seeding := filepath.Join(t.TempDir(), "original.mkv")
	if err := os.Link(source, seeding); err != nil {
		t.Fatal(err)
	}
	original := read(t, seeding)
	for _, name := range []string{"Show.S01E03.mp4", "Show.S01E04.mkv"} {
		path := filepath.Join(fixture.dir, name)
		if filepath.Ext(path) == ".mp4" {
			libraryEncode(t, path, false)
			fixture.add(t, path, libraryProbe(t, path))
		} else {
			write(t, path, "undecided")
			fixture.add(t, path, nil)
		}
	}
	side := stem + ".en.forced.sdh.srt"
	external := stem + ".de.srt"
	addSide := func(path string) int32 {
		write(t, path, "old subtitle")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		identity := library.IdentifyFile(info)
		return fixture.id(t, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,device,inode) VALUES($1,$2,'de',false,false,'external',$3,$4,now(),$5,$6) RETURNING id`,
			id, path, info.Size(), info.ModTime().Truncate(time.Microsecond), int64(identity.Device), int64(identity.Inode)) //nolint:gosec // Preserve unsigned file identity bits.
	}
	sid, externalID := addSide(side), addSide(external)
	probeLog, encoderLog := filepath.Join(t.TempDir(), "probes"), filepath.Join(t.TempDir(), "encodes")
	p := NewPreparer(ffprobe.New(libraryTool(t, "ffprobe", "echo call >> '"+probeLog+"'")), ffmpeg.New(libraryTool(t, "ffmpeg", "echo call >> '"+encoderLog+"'")))
	worker := NewWorker(t.Context())
	defer worker.Close()
	job := NewLibraryJob(fixture.catalog, fixture.store, worker, p)
	resume := libraryBarrier(t, worker)
	daily := func() { libraryRun(t, fixture.store, job.Register, libraryTask) }
	daily()
	identity := sourceKey(t, source).Identity
	worker.mu.Lock()
	admitted := len(worker.queue) == 1 && worker.queue[0].key.Identity == identity
	worker.mu.Unlock()
	if !admitted {
		t.Fatal("expected exactly one queued descriptor for the multi-episode MKV")
	}
	if logCount(t, probeLog) != 0 || logCount(t, encoderLog) != 0 {
		t.Fatal("discovery probed or encoded while worker was blocked")
	}
	resume()
	libraryBarrier(t, worker)()
	if n := logCount(t, encoderLog); n != 1 {
		t.Fatalf("%d FFmpeg starts, issues: %+v", n, fixture.issues(t))
	}
	check := func() {
		t.Helper()
		if _, err := os.Stat(source); !os.IsNotExist(err) {
			t.Fatalf("source remains: %v; issues: %+v", err, fixture.issues(t))
		}
		if read(t, seeding) != original {
			t.Fatal("seeding hard link changed")
		}
		want := libraryProbe(t, mp4)
		videoStat, err := os.Stat(mp4)
		if err != nil {
			t.Fatal(err)
		}
		var path, raw string
		var size int64
		var modified time.Time
		if err := fixture.pool.QueryRow(t.Context(), `SELECT path,size_bytes,modified_at,media_info FROM media_files WHERE id=$1`, id).Scan(&path, &size, &modified, &raw); err != nil {
			t.Fatal(err)
		}
		var got ffprobe.Snapshot
		if err := json.Unmarshal([]byte(raw), &got); err != nil || !reflect.DeepEqual(*want, got) || path != mp4 || size != videoStat.Size() || !modified.Equal(videoStat.ModTime().Truncate(time.Microsecond)) {
			t.Fatalf("incorrect row after normalization: %s %d %v %s", path, size, modified, raw)
		}
		if count := fixture.id(t, `SELECT count(*) FROM episodes WHERE media_file_id=$1`, id); count != 2 {
			t.Fatalf("episode links=%d", count)
		}
		stat, err := os.Stat(side)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(read(t, side), "Clearly audible!") || read(t, external) != "old subtitle" || fixture.id(t, `SELECT count(*) FROM subtitle_files WHERE media_file_id=$1 AND ((id=$2 AND path=$3 AND language='en' AND forced AND hearing_impaired AND origin='extracted' AND size_bytes=$4 AND modified_at=$5) OR (id=$6 AND path=$7 AND origin='external'))`, id, sid, side, stat.Size(), stat.ModTime().Truncate(time.Microsecond), externalID, external) != 2 {
			t.Fatal("sidecar content, identity, flags or stat changed incorrectly")
		}
		if fixture.id(t, `SELECT count(*) FROM history WHERE event='imported'`) != 0 {
			t.Fatal("rewrite recorded an import")
		}
	}
	check()
	if fixture.pending(t, id) {
		t.Fatal("published rewrite left the file pending")
	}
	n := logCount(t, probeLog)
	daily()
	libraryBarrier(t, worker)()
	if logCount(t, encoderLog) != 1 || logCount(t, probeLog) != n {
		t.Fatal("second discovery submitted work")
	}
	fixture.scan(t)
	check()
}

func TestLibraryReportsWorkerSourceStatFailure(t *testing.T) {
	fixture := newLibraryFixture(t)
	path := filepath.Join(fixture.dir, "Show.S01E01.mkv")
	libraryEncode(t, path, false)
	id := fixture.add(t, path, libraryProbe(t, path))
	worker := NewWorker(t.Context())
	defer worker.Close()
	job := NewLibraryJob(fixture.catalog, fixture.store, worker, preparer(t, executable(t, "ffmpeg")))
	resume := libraryBarrier(t, worker)
	libraryRun(t, fixture.store, job.Register, libraryTask)

	// Invalidate the real descriptor after the catalog's checks, but before
	// the worker's independent fstat. The confined open itself still succeeds.
	worker.mu.Lock()
	if len(worker.queue) != 1 {
		worker.mu.Unlock()
		t.Fatal("expected a queued library rewrite")
	}
	queued := worker.queue[0]
	openSource := queued.job.Open
	queued.job.Open = func(ctx context.Context) (*os.File, error) {
		src, err := openSource(ctx)
		if err != nil {
			return nil, err
		}
		return src, src.Close()
	}
	worker.mu.Unlock()
	ticket := submit(t, worker, queued.key, Job{})
	if !ticket.Coalesced {
		t.Fatal("could not join the queued library rewrite")
	}
	resume()
	var statErr *os.PathError
	if err := ticket.Wait(t.Context()); !errors.As(err, &statErr) || statErr.Op != "stat" || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("expected worker fstat on closed source, got %v", err)
	}
	issues := fixture.issues(t)
	issue := issues[fileScope(id)]
	if len(issues) != 1 || issue.Subject != path || issue.Reason != "transcode_failed" || issue.Params["error"] != statErr.Error() {
		t.Fatalf("worker fstat failure did not reconcile file scope: %+v", issues)
	}
	if !fixture.pending(t, id) {
		t.Fatal("a failed rewrite decided the file")
	}
}

func TestRewriteIssuesSurviveReadmissionAndFailedScanProbe(t *testing.T) {
	fixture := newLibraryFixture(t)
	var paths []string
	var ids []int32
	for i := 1; i <= 3; i++ {
		path := filepath.Join(fixture.dir, fmt.Sprintf("Show.S01E%02d.mkv", i))
		libraryEncode(t, path, false)
		paths = append(paths, path)
		ids = append(ids, fixture.add(t, path, libraryProbe(t, path)))
	}
	fail := filepath.Join(t.TempDir(), "fail")
	write(t, fail, "fail all three preparations")
	p := preparer(t, libraryTool(t, "ffmpeg", "if test -e '"+fail+"'; then exit 7; fi"))
	worker := NewWorker(t.Context())
	defer worker.Close()
	job := NewLibraryJob(fixture.catalog, fixture.store, worker, p)
	daily := func() { libraryRun(t, fixture.store, job.Register, libraryTask) }
	daily()
	libraryBarrier(t, worker)()
	first := fixture.issues(t)
	if len(first) != 3 {
		t.Fatalf("initial transcode issues: %+v", first)
	}
	for i, id := range ids {
		issue := first[fileScope(id)]
		if issue.Subject != paths[i] || issue.Reason != "transcode_failed" || !strings.Contains(issue.Params["error"], "ffmpeg") {
			t.Fatalf("unexpected worker issue: %+v", issue)
		}
	}
	if err := os.Remove(paths[1]); err != nil {
		t.Fatal(err)
	}
	damaged := paths[2]
	stat, err := os.Stat(damaged)
	if err != nil {
		t.Fatal(err)
	}
	write(t, damaged, strings.Repeat("x", int(stat.Size())))
	if err := os.Chtimes(damaged, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	fixture.exec(t, `UPDATE media_files SET media_info=NULL WHERE id=$1`, ids[2])
	fixture.scan(t)
	if fixture.id(t, `SELECT count(*) FROM issues WHERE source='library.scan' AND reason='probe_failed' AND subject=$1`, damaged) != 1 || fixture.id(t, `SELECT count(*) FROM media_files WHERE id=$1`, ids[1]) != 0 {
		t.Fatal("scan did not remove B and leave a failed probe on C")
	}
	resume := libraryBarrier(t, worker)
	daily()
	during := fixture.issues(t)
	if len(during) != 2 || during[fileScope(ids[0])].ID != first[fileScope(ids[0])].ID || during[fileScope(ids[2])].ID != first[fileScope(ids[2])].ID {
		t.Fatalf("readmission changed unresolved issues: %+v", during)
	}
	if err := os.Remove(fail); err != nil {
		t.Fatal(err)
	}
	resume()
	libraryBarrier(t, worker)()
	final := fixture.issues(t)
	if len(final) != 1 || final[fileScope(ids[2])].ID != first[fileScope(ids[2])].ID {
		t.Fatalf("issues after retry: %+v", final)
	}
	if _, err := os.Stat(strings.TrimSuffix(paths[0], ".mkv") + ".mp4"); err != nil {
		t.Fatal(err)
	}
}

func libraryEventually(t *testing.T, what string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("timeout: ", what)
}

func TestQueuedRewriteNeverReplacesARacingSource(t *testing.T) {
	for _, point := range []string{"before dequeue", "during staging", "before backup rename"} {
		t.Run(point, func(t *testing.T) {
			fixture := newLibraryFixture(t)
			path := filepath.Join(fixture.dir, "Show.S01E01.mkv")
			libraryEncode(t, path, false)
			id := fixture.add(t, path, libraryProbe(t, path))
			catalogRow := func() string {
				var raw string
				if err := fixture.pool.QueryRow(t.Context(), `SELECT to_jsonb(f)::text FROM media_files f WHERE id=$1`, id).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				return raw
			}
			original := catalogRow()
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			replacement := filepath.Join(t.TempDir(), "replacement")
			write(t, replacement, strings.Repeat("x", int(info.Size())))
			if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
				t.Fatal(err)
			}
			expected, err := os.Stat(replacement)
			if err != nil {
				t.Fatal(err)
			}
			gate := filepath.Join(t.TempDir(), "resume")
			calls := filepath.Join(t.TempDir(), "ffmpeg-starts")
			script := "echo started >> '" + calls + "'"
			if point == "during staging" {
				script += "\nwhile ! test -e '" + gate + "'; do sleep .02; done"
			}
			p := preparer(t, libraryTool(t, "ffmpeg", script))
			worker := NewWorker(t.Context())
			defer worker.Close()
			job := NewLibraryJob(fixture.catalog, fixture.store, worker, p)
			var resume func()
			switch point {
			case "before dequeue":
				resume = libraryBarrier(t, worker)
			case "during staging":
				resume = func() { write(t, gate, "go") }
			case "before backup rename":
				// Block the durable 'prepared' transition: Finish has captured and synced
				// every expected identity but has not yet attempted the first backup rename.
				fixture.exec(t, `CREATE FUNCTION hold_prepared() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(81744); RETURN NEW; END $$; CREATE TRIGGER hold_prepared BEFORE UPDATE ON file_publications FOR EACH ROW WHEN (NEW.phase='prepared' AND OLD.phase='staging') EXECUTE FUNCTION hold_prepared()`)
				holder, err := fixture.pool.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = holder.Rollback(t.Context()) }()
				if _, err := holder.Exec(t.Context(), `SELECT pg_advisory_xact_lock(81744)`); err != nil {
					t.Fatal(err)
				}
				resume = func() {
					if err := holder.Commit(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
			}
			libraryRun(t, fixture.store, job.Register, libraryTask)
			switch point {
			case "during staging":
				libraryEventually(t, "FFmpeg starting", func() bool { return logCount(t, calls) != 0 })
			case "before backup rename":
				libraryEventually(t, "locked prepared journal", func() bool {
					return fixture.id(t, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND objid=81744 AND NOT granted`) > 0
				})
			}
			if err := os.Rename(replacement, path); err != nil {
				t.Fatal(err)
			}
			resume()
			libraryBarrier(t, worker)()
			got, err := os.Stat(path)
			if err != nil || !os.SameFile(got, expected) || read(t, path) != strings.Repeat("x", int(info.Size())) {
				t.Fatalf("racing replacement disappeared or changed: %v", err)
			}
			if _, err := os.Stat(strings.TrimSuffix(path, ".mkv") + ".mp4"); !os.IsNotExist(err) {
				t.Fatalf("stale MP4: %v", err)
			}
			if original != catalogRow() {
				t.Fatal("worker wrote stale snapshot or changed the catalog row")
			}
			if fixture.id(t, `SELECT count(*) FROM file_publications`) != 0 {
				t.Fatal("recoverable source race left a pending journal")
			}
			if issues := fixture.issues(t); len(issues) != 1 || issues[fileScope(id)].Reason != "transcode_failed" {
				t.Fatalf("worker failure did not reconcile file scope: %+v", issues)
			}
			if point == "before dequeue" && logCount(t, calls) != 0 {
				t.Fatal("worker encoded a superseded candidate")
			}
		})
	}
}
