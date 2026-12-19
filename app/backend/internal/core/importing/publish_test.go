package importing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// Only the remote client is synthetic. The gate, worker, encoder, journal and catalog are real.
type publishTorrent struct {
	downloadclients.Session
	items    []downloadclients.Item
	manifest *downloadclients.Manifest
}

func (p publishTorrent) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }

func (p publishTorrent) Open(_, _ json.RawMessage) (downloadclients.Session, error) { return p, nil }

func (p publishTorrent) Poll(context.Context) ([]downloadclients.Item, error) { return p.items, nil }

func (p publishTorrent) Delete(context.Context, []string, bool) error { return nil }

func (p publishTorrent) Files(context.Context, string) (downloadclients.Manifest, error) {
	return *p.manifest, nil
}

type publishFixture struct {
	*Service
	downloads, titlePath string
	w                    itemWork
	driver               publishTorrent
	stopQueue            func()
}

func pubCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixtureBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // Read media from the test's temporary directories.
	pubCheck(t, err)
	return data
}

func (fixture publishFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := fixture.pool.Exec(t.Context(), sql, args...)
	pubCheck(t, err)
}

func newPublisher(t *testing.T, kind library.MediaKind, names ...string) *publishFixture {
	t.Helper()
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	pubCheck(t, err)
	t.Cleanup(pool.Close)
	service := &Service{pool: pool, catalog: library.New(library.NewStore(pool), library.Dependencies{}), tracker: activity.NewStore(pool), profiles: profiles.NewStore(pool), preparer: transcoding.NewPreparer(ffprobe.New("ffprobe"), ffmpeg.New("ffmpeg")), worker: transcoding.NewWorker(ctx)}
	t.Cleanup(service.worker.Close)
	fixture := &publishFixture{Service: service, downloads: canonicalTempDir(t)}
	root, err := service.catalog.AddRootFolder(ctx, kind, t.TempDir())
	pubCheck(t, err)
	fixture.titlePath = filepath.Join(root.Path, "Catalog folder")
	pubCheck(t, os.Mkdir(fixture.titlePath, 0o700))
	fixture.exec(t, `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 VALUES ($1,'Test',true,'[{"name":"Bluray-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','Bluray-1080p',0,0,1,'profile')`, kind)
	category := "movies"
	if kind == library.MediaMovie {
		fixture.exec(t, `INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at) VALUES(1,'Film','film',2000,'','de','de',$1,'released',1,now())`, fixture.titlePath)
	} else {
		category = "tv"
		fixture.exec(t, `INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,year,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) VALUES(1,1,'Show','show',2000,'','de','de','continuing','standard',$1,true,1,now())`, fixture.titlePath)
		fixture.exec(t, `INSERT INTO seasons VALUES (1,1,true); INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) VALUES(1,1,1,1,'One',''),(1,1,2,2,'Two','')`)
	}
	fixture.exec(t, `INSERT INTO trash_guide_indexes(media_kind,guide_commit,format,entries,downloaded_at) VALUES ('movie','guide',2,'{"Naming":{"movie":{"standard":"{Movie CleanTitle} {MediaInfo AudioCodec}","alternate":"{Original Title}"}}}',now()),('series','guide',2,'{"Naming":{"season":{"default":"Season {season:00}"},"episodes.standard":{"default":"{Series CleanTitleWithoutYear} S{season:00}E{episode:00}"}}}',now());INSERT INTO download_clients(name,kind,enabled,is_default,settings) VALUES('fixture','qbittorrent',true,true,'{}')`)
	pubCheck(t, service.catalog.UpdateLanguages(ctx, library.Languages{Native: "de", Foreign: "en"}))
	driver := publishTorrent{items: []downloadclients.Item{{ID: "torrent", Name: names[0], Category: category, Status: downloadclients.Completed}}}
	if len(names) == 2 {
		path := filepath.Join(root.Path, "Second title folder")
		pubCheck(t, os.Mkdir(path, 0o700))
		fixture.exec(t, `INSERT INTO movies(tmdb_id,title,clean_title,year,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at) VALUES(2,'Second','second',2000,'','de','de',$1,'released',1,now())`, path)
		driver.items = append(driver.items, downloadclients.Item{ID: "two", Name: names[len(names)-1], Category: category, Status: downloadclients.Completed})
	}
	driver.manifest = new(downloadclients.Manifest)
	fixture.driver = driver
	fixture.startPublisherQueue(t)
	return fixture
}

func (fixture *publishFixture) startPublisherQueue(t *testing.T) {
	t.Helper()
	service := fixture.Service
	ctx := t.Context()
	service.tracker = activity.NewStore(service.pool)
	service.requests = make(chan request)
	service.downloadRoot = fixture.downloads
	media := activity.Media{MovieID: 1}
	if fixture.driver.items[0].Category == "tv" {
		media = activity.Media{SeriesID: 1, EpisodeIDs: []int32{1}}
	}
	service.queue = downloadclients.NewQueue(downloadclients.NewStore(service.pool, nil), []downloadclients.Driver{fixture.driver}, nil)
	service.queue.SetActivity(service.tracker, func() activity.Identify {
		return func(_ context.Context, item activity.Item, _, _ bool) (activity.Identification, error) {
			if item.ID == "two" {
				return activity.Identification{Media: activity.Media{MovieID: 2}}, nil
			}
			return activity.Identification{Media: media}, nil
		}
	})
	run, cancel := context.WithCancel(ctx)
	_, events := service.queue.Subscribe(run)
	done := make(chan error, 1)
	go func() { done <- service.queue.Run(run) }()
	fixture.stopQueue = sync.OnceFunc(func() { cancel(); pubCheck(t, <-done) })
	t.Cleanup(fixture.stopQueue)
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		views := service.queue.Snapshot()
		if len(views) == 1 && views[0].State.Status == downloadclients.Connected && len(views[0].Items) == len(fixture.driver.items) {
			fixture.w = itemWork{clientID: 1, session: views[0].State.SessionID, item: views[0].Items[0]}
			if fixture.w.item.Link == nil {
				t.Fatal("no live link")
			}
			return
		}
		select {
		case <-events:
		case <-timer.C:
			t.Fatal("poll did not connect")
		}
	}
}

func encodeDownload(t *testing.T, path string, extra ...string) {
	t.Helper()
	args := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=size=32x32:rate=4:duration=2", "-f", "lavfi", "-i", "sine=duration=2"}
	args = append(args, extra...)
	args = append(args, "-c:v", "libx264", "-bf", "0", "-metadata:s:a:0", "language=ger", path)
	out, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("create media: %v: %s", err, out)
	}
}

func (fixture publishFixture) inspect(t *testing.T, filenames ...string) inspectedVideo {
	t.Helper()
	ctx := t.Context()
	var files []downloadclients.ManifestFile
	for _, name := range filenames {
		info, err := os.Stat(filepath.Join(fixture.downloads, name))
		pubCheck(t, err)
		files = append(files, downloadclients.ManifestFile{Name: name, Size: info.Size(), Priority: 1, Progress: 1})
	}
	cat, err := grabbing.LoadCatalog(ctx, fixture.pool, time.Now())
	pubCheck(t, err)
	*fixture.driver.manifest = downloadclients.Manifest{SavePath: fixture.downloads, Files: files}
	res, err := inspectManifest(fixture.downloads, *fixture.driver.manifest, cat, fixture.w.item.Link.MovieID, fixture.w.item.Link.SeriesID, nil)
	pubCheck(t, err)
	if len(res.Issues) != 0 || len(res.Files) != 1 {
		t.Fatalf("inspection = %+v", res)
	}
	return res.Files[0]
}

func (fixture publishFixture) count(t *testing.T, sql string, want int) {
	t.Helper()
	var n int
	pubCheck(t, fixture.pool.QueryRow(t.Context(), sql).Scan(&n))
	if n != want {
		t.Fatalf("%s = %d, want %d", sql, n, want)
	}
}

func TestPublishConformingMovie(t *testing.T) {
	for _, mode := range []string{"hardlink", "copy"} {
		t.Run(mode, func(t *testing.T) {
			const name = "Film.2000.1080p.BluRay-GRP.mp4"
			fixture := newPublisher(t, library.MediaMovie, name)
			ctx := t.Context()
			pubCheck(t, fixture.catalog.UpdateMediaManagement(ctx, library.MediaManagement{ImportMode: mode}))
			source := filepath.Join(fixture.downloads, name)
			encodeDownload(t, source, "-c:a", "aac")
			old, err := os.Stat(source)
			pubCheck(t, err)
			want := fixtureBytes(t, source)
			video := fixture.inspect(t, name)
			for range 2 {
				reason, err := fixture.publish(ctx, fixture.w, video)
				if reason != "" || err != nil {
					t.Fatalf("publish = %s, %v", reason, err)
				}
			}
			movie, err := fixture.catalog.GetMovie(ctx, 1)
			pubCheck(t, err)
			target := filepath.Join(fixture.titlePath, "Film AAC.mp4")
			if movie.File == nil || movie.File.Path != target || movie.File.Snapshot == nil || movie.File.Quality != "Bluray-1080p" {
				t.Fatalf("published file = %+v", movie.File)
			}
			info, err := os.Stat(target)
			pubCheck(t, err)
			if os.SameFile(old, info) != (mode == "hardlink") || movie.File.SizeBytes != info.Size() || !movie.File.ModifiedAt.Equal(info.ModTime().Truncate(time.Microsecond)) {
				t.Fatal("wrong installed inode or catalog stat")
			}
			pubCheck(t, os.Remove(source))
			got := fixtureBytes(t, target)
			if !bytes.Equal(want, got) {
				t.Fatal("library bytes changed")
			}
			fixture.count(t, `SELECT count(*) FROM history WHERE event='imported' AND movie_id=1 AND download_id='torrent'`, 1)
			fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
		})
	}
}

func TestCleanupRetainsSourceWhenCreditedLibraryCopyIsGone(t *testing.T) {
	for _, loss := range []string{"missing file", "scan removed row", "symlink to a readable file"} {
		t.Run(loss, func(t *testing.T) {
			const name = "Film.2000.1080p.BluRay-GRP.mp4"
			fixture := newPublisher(t, library.MediaMovie, name)
			ctx := t.Context()
			encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
			video := fixture.inspect(t, name)
			reason, err := fixture.publish(ctx, fixture.w, video)
			if reason != "" || err != nil {
				t.Fatalf("publish = %s, %v", reason, err)
			}
			movie, err := fixture.catalog.GetMovie(ctx, 1)
			pubCheck(t, err)
			backup := filepath.Join(fixture.titlePath, ".backup.mp4")
			pubCheck(t, os.Rename(movie.File.Path, backup))
			switch loss {
			case "scan removed row":
				fixture.exec(t, `DELETE FROM media_files WHERE id=$1`, movie.File.ID)
			case "symlink to a readable file":
				pubCheck(t, os.Symlink(filepath.Base(backup), movie.File.Path))
			}
			pubCheck(t, fixture.process(ctx, fixture.w, nil))
			if !fixture.tracker.Present(1, "torrent") {
				t.Fatal("cleaned up the download without a readable library copy")
			}
			var issueID int32
			pubCheck(t, fixture.pool.QueryRow(ctx, `SELECT id FROM issues WHERE source='downloads.import' AND scope='1/torrent' AND subject=$1 AND reason='import_file_failed'`, name).Scan(&issueID))
			if loss == "missing file" {
				pubCheck(t, os.Rename(backup, movie.File.Path))
				pubCheck(t, fixture.process(ctx, fixture.w, map[int32]bool{issueID: true}))
				if fixture.tracker.Present(1, "torrent") {
					t.Fatal("restoring the library copy and retrying did not release the download")
				}
				fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 1)
			}
		})
	}
}

func TestCleanupRetainsCatalogFileAlsoListedInTorrent(t *testing.T) {
	const name = "Film.2000.1080p.BluRay-GRP.mp4"
	fixture := newPublisher(t, library.MediaMovie, name)
	fixture.exec(t, `UPDATE trash_guide_indexes SET entries='{"Naming":{"movie":{"standard":"{Original Title}"}}}' WHERE media_kind='movie'`)
	ctx := t.Context()
	encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
	video := fixture.inspect(t, name)
	reason, err := fixture.publish(ctx, fixture.w, video)
	if reason != "" || err != nil {
		t.Fatalf("publish = %s, %v", reason, err)
	}
	movie, err := fixture.catalog.GetMovie(ctx, 1)
	pubCheck(t, err)
	listed := filepath.Base(movie.File.Path)
	// A case-insensitive volume can name the same directory entry two ways.
	if _, err := os.Stat(filepath.Join(fixture.titlePath, strings.ToUpper(listed))); err == nil {
		listed = strings.ToUpper(listed)
	}
	fixture.downloadRoot = fixture.titlePath
	*fixture.driver.manifest = downloadclients.Manifest{SavePath: fixture.titlePath, Files: []downloadclients.ManifestFile{
		{Name: listed, Size: movie.File.SizeBytes, Priority: 1, Progress: 1},
	}}
	pubCheck(t, fixture.process(ctx, fixture.w, nil))
	fixture.count(t, `SELECT count(*) FROM issues WHERE scope='1/torrent' AND reason='import_file_failed'`, 1)
	if !fixture.tracker.Present(1, "torrent") {
		t.Fatal("removed a torrent that now owns the library file")
	}
}

func TestPublishUsesCurrentMovieNaming(t *testing.T) {
	const first = "Film.2000.1080p.BluRay.mp4"
	const second = "Second.2000.1080p.BluRay.mp4"
	fixture := newPublisher(t, library.MediaMovie, first, second)
	for i, name := range []string{first, second} {
		if i == 1 {
			fixture.exec(t, `INSERT INTO settings(key,value) VALUES('profiles.trash_sync','{"movie":{"media_naming":{"movie":"alternate"}}}')`)
			fixture.w.item = fixture.queue.Snapshot()[0].Items[1]
		}
		encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
		video := fixture.inspect(t, name)
		reason, err := fixture.publish(t.Context(), fixture.w, video)
		if reason != "" || err != nil {
			t.Fatalf("%s: %s %v", name, reason, err)
		}
	}
	for i, want := range []string{"Film AAC.mp4", second} {
		movie, err := fixture.catalog.GetMovie(t.Context(), int32(i+1))
		pubCheck(t, err)
		if movie.File == nil || movie.File.Path != filepath.Join(movie.Path, want) {
			t.Fatalf("movie %d: %+v", i+1, movie.File)
		}
		_, err = os.Stat(movie.File.Path)
		pubCheck(t, err)
	}
}

func TestPublishCrossDeviceHardlinkRefusesWithoutCopy(t *testing.T) {
	base := os.Getenv("ARMADARR_TEST_OTHER_MOUNT")
	if base == "" {
		base = "/dev/shm"
	}
	dir, err := os.MkdirTemp(base, "armadarr-import-") //nolint:usetesting // Must reside on another filesystem.
	if err != nil && os.Getenv("ARMADARR_TEST_OTHER_MOUNT") == "" {
		t.Skipf("no second writable filesystem: %v", err)
	}
	pubCheck(t, err)
	t.Cleanup(func() { pubCheck(t, os.RemoveAll(dir)) }) //nolint:gosec // MkdirTemp created this private directory on the second mount.
	const name = "Show.S01E01.1080p.BluRay.mp4"
	fixture := newPublisher(t, library.MediaSeries, name)
	fixture.downloads, err = filepath.EvalSymlinks(dir)
	pubCheck(t, err)
	src := filepath.Join(fixture.downloads, name)
	encodeDownload(t, src, "-c:a", "aac")
	video := fixture.inspect(t, name)
	reason, err := fixture.publish(t.Context(), fixture.w, video)
	if reason != "import_failed" || !errors.Is(err, syscall.EXDEV) {
		t.Fatalf("cross-device hardlink = %s, %v", reason, err)
	}
	entries, err := os.ReadDir(fixture.titlePath)
	pubCheck(t, err)
	if len(entries) != 0 {
		t.Fatalf("library folder not empty: %v", entries)
	}
	pubCheck(t, video.Source.Validate())
	fixture.downloadRoot = fixture.downloads
	pubCheck(t, fixture.process(t.Context(), fixture.w, nil))
	fixture.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import' AND scope='1/torrent' AND reason='import_file_failed'`, 1)
	fixture.count(t, `SELECT count(*) FROM media_files`, 0)
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
	fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
}

// Seed an actual playable old release, using scanner stat precision.
func (fixture publishFixture) oldRelease(t *testing.T, name, quality string, shared bool) (string, string) {
	t.Helper()
	path := filepath.Join(fixture.titlePath, name)
	pubCheck(t, os.MkdirAll(filepath.Dir(path), 0o700))
	encodeDownload(t, path, "-c:a", "aac")
	info, err := os.Stat(path)
	pubCheck(t, err)
	link := fixture.w.item.Link
	fixture.exec(t, `INSERT INTO media_files(movie_id,series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES(nullif($1,0),nullif($2,0),$3,$4,$5,$6,1,now())`, link.MovieID, link.SeriesID, path, info.Size(), info.ModTime().Truncate(time.Microsecond), quality)
	sub := strings.TrimSuffix(path, filepath.Ext(path)) + ".en.srt"
	writeImportFixture(t, sub, "old subtitle")
	subinfo, err := os.Stat(sub)
	pubCheck(t, err)
	identity := library.IdentifyFile(subinfo)
	fixture.exec(t, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,device,inode) VALUES(1,$1,'en',false,false,'external',$2,$3,now(),$4,$5)`,
		sub, subinfo.Size(), subinfo.ModTime().Truncate(time.Microsecond), int64(identity.Device), int64(identity.Inode)) //nolint:gosec // Preserve unsigned file identity bits.
	if link.SeriesID != 0 {
		fixture.exec(t, `UPDATE episodes SET media_file_id=1 WHERE id=1 OR $1`, shared)
	}
	return path, sub
}

func TestPublishEpisodeUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name, quality, release string
		shared                 bool
		reason                 string
	}{
		{"outranked", "Bluray-1080p", "Show.S01E01.720p.HDTV.mp4", false, "not_an_upgrade"},
		{"shared", "HDTV-720p", "Show.S01E01.1080p.BluRay.mp4", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newPublisher(t, library.MediaSeries, tc.release)
			old, sub := fixture.oldRelease(t, "Show.S01E01E02.mp4", tc.quality, tc.shared)
			oldStat, err := os.Stat(old)
			pubCheck(t, err)
			encodeDownload(t, filepath.Join(fixture.downloads, tc.release), "-c:a", "aac")
			video := fixture.inspect(t, tc.release)
			reason, err := fixture.publish(t.Context(), fixture.w, video)
			if string(reason) != tc.reason || (err != nil) != (tc.reason != "") {
				t.Fatalf("publish = %s, %v", reason, err)
			}
			current, err := os.Stat(old)
			pubCheck(t, err)
			if !os.SameFile(oldStat, current) {
				t.Fatal("replaced old file")
			}
			assertSourceBytes(t, sub, "old subtitle")
			series, err := fixture.catalog.GetSeries(t.Context(), 1)
			pubCheck(t, err)
			first, second := series.Seasons[0].Episodes[0], series.Seasons[0].Episodes[1]
			if tc.shared {
				if first.File == nil || first.File.Path != filepath.Join(fixture.titlePath, "Season 01/Show S01E01.mp4") || second.File == nil || second.File.ID != 1 || second.File.Path != old || len(second.File.Subtitles) != 1 {
					t.Fatalf("episode files = %+v and %+v", first.File, second.File)
				}
				fixture.count(t, `SELECT count(*) FROM history WHERE event='imported' AND series_id=1 AND episode_id=1`, 1)
			} else {
				pubCheck(t, fixture.process(t.Context(), fixture.w, nil))
				fixture.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import' AND scope='1/torrent' AND reason='not_an_upgrade'`, 1)
				if first.File == nil || first.File.ID != 1 || first.File.Path != old || second.File != nil {
					t.Fatalf("episode files = %+v and %+v", first.File, second.File)
				}
				fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
				holds, err := fixture.tracker.Reservations(t.Context())
				pubCheck(t, err)
				if len(holds) != 1 || !slices.Equal(holds[0].EpisodeIDs, []int32{1}) {
					t.Fatalf("holds = %+v", holds)
				}
			}
			fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
		})
	}
}

func publishGermanSource(t *testing.T, fixture *publishFixture, name string) []string {
	t.Helper()
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	embedded := filepath.Join(t.TempDir(), "sub.srt")
	writeImportFixture(t, embedded, "1\n00:00:00,100 --> 00:00:01,400\nGuten Tag\n\n")
	encodeDownload(t, filepath.Join(fixture.downloads, name), "-i", embedded, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:a", "dca", "-strict", "-2", "-c:s", "srt", "-metadata:s:s:0", "language=ger", "-disposition:s:0", "forced")
	names := []string{name}
	for _, sub := range []string{stem + ".en.srt", stem + ".de.forced.srt", stem + ".srt", "Subs/" + stem + ".it.srt"} {
		writeImportFixture(t, filepath.Join(fixture.downloads, sub), sub)
		names = append(names, sub)
	}
	writeImportFixture(t, filepath.Join(fixture.downloads, stem+".fr.srt"), "unlisted")
	return names
}

func TestPublishNormalizedSubtitlesAndFailedCreditRollback(t *testing.T) {
	const name = "Film.2000.1080p.BluRay-GRP.mkv"
	fixture := newPublisher(t, library.MediaMovie, name)
	old, oldSub := fixture.oldRelease(t, "Film AAC.mp4", "HDTV-720p", false)
	before, err := os.Stat(old)
	pubCheck(t, err)
	names := publishGermanSource(t, fixture, name)
	video := fixture.inspect(t, names...)
	source := filepath.Join(fixture.downloads, name)
	sourceBytes := fixtureBytes(t, source)
	fixture.exec(t, `CREATE SEQUENCE credit_attempt; CREATE FUNCTION reject_credit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM nextval('credit_attempt'); RAISE EXCEPTION 'credit rollback test'; END $$; CREATE TRIGGER reject_credit BEFORE INSERT ON history FOR EACH ROW WHEN (NEW.event='imported') EXECUTE FUNCTION reject_credit()`)
	reason, err := fixture.publish(t.Context(), fixture.w, video)
	fixture.count(t, `SELECT count(*) FROM credit_attempt WHERE is_called`, 1)
	if err == nil || reason == "" {
		t.Fatalf("rollback = %s, %v", reason, err)
	}
	after, err := os.Stat(old)
	pubCheck(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("rollback did not restore old video")
	}
	assertSourceBytes(t, oldSub, "old subtitle")
	fixture.count(t, `SELECT count(*) FROM media_files WHERE id=1 AND quality='HDTV-720p'`, 1)
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
	fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
	fixture.exec(t, `DROP TRIGGER reject_credit ON history`)
	reason, err = fixture.publish(t.Context(), fixture.w, video)
	if reason != "" || err != nil {
		t.Fatalf("retry = %s, %v", reason, err)
	}
	movie, err := fixture.catalog.GetMovie(t.Context(), 1)
	pubCheck(t, err)
	if movie.File == nil || movie.File.Path != old || movie.File.Snapshot == nil || movie.File.Snapshot.Tracks[1].Codec != "aac" || len(movie.File.Subtitles) != 2 || movie.File.TranscodePending {
		t.Fatalf("finished movie = %+v", movie.File)
	}
	entries, err := os.ReadDir(fixture.titlePath)
	pubCheck(t, err)
	if len(entries) != 3 {
		t.Fatalf("extra or missing files: %v", entries)
	}
	for _, subtitle := range movie.File.Subtitles {
		switch subtitle.Origin {
		case "extracted":
			data := fixtureBytes(t, subtitle.Path)
			if !subtitle.Forced || subtitle.Language != "de" || subtitle.Path != filepath.Join(fixture.titlePath, "Film AAC.de.forced.srt") || !bytes.Contains(data, []byte("Guten Tag")) {
				t.Fatalf("extracted subtitle: %+v %s", subtitle, data)
			}
		case "external":
			if subtitle.Path != oldSub || subtitle.Language != "en" {
				t.Fatalf("external subtitle: %+v", subtitle)
			}
			assertSourceBytes(t, subtitle.Path, names[1])
		default:
			t.Fatalf("unexpected subtitle: %+v", subtitle)
		}
	}
	got := fixtureBytes(t, source)
	if !bytes.Equal(got, sourceBytes) {
		t.Fatal("changed seeding MKV")
	}
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 1)
}

func TestPublishOriginalTitlesOfPackArePerFile(t *testing.T) {
	fixture := newPublisher(t, library.MediaSeries, "Show.S01.1080p.BluRay-WholeSeason")
	ctx := t.Context()
	fixture.exec(t, `UPDATE trash_guide_indexes SET entries='{"Naming":{"season":{"default":"Season {season:00}"},"episodes.standard":{"default":"{Original Title}"}}}' WHERE media_kind='series'`)
	names := []string{"Show.S01E01.720p.HDTV-First.mp4", "Show.S01E02.1080p.BluRay-Second.mp4"}
	var manifest downloadclients.Manifest
	manifest.SavePath = fixture.downloads
	for _, name := range names {
		encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
		info, err := os.Stat(filepath.Join(fixture.downloads, name))
		pubCheck(t, err)
		manifest.Files = append(manifest.Files, downloadclients.ManifestFile{Name: name, Size: info.Size(), Priority: 1, Progress: 1})
	}
	*fixture.driver.manifest = manifest
	pubCheck(t, fixture.process(ctx, fixture.w, nil))
	series, err := fixture.catalog.GetSeries(ctx, 1)
	pubCheck(t, err)
	for i, name := range names {
		file := series.Seasons[0].Episodes[i].File
		if file == nil || file.Path != filepath.Join(fixture.titlePath, "Season 01", name) || file.SceneName == nil || *file.SceneName != strings.TrimSuffix(name, ".mp4") || file.ReleaseGroup == nil || *file.ReleaseGroup != []string{"First", "Second"}[i] || file.Quality != []string{"HDTV-720p", "Bluray-1080p"}[i] {
			t.Fatalf("episode %d file = %+v", i+1, file)
		}
	}
	fixture.count(t, `SELECT count(DISTINCT episode_id) FROM history WHERE event='imported' AND source_title='Show.S01.1080p.BluRay-WholeSeason'`, 2)
}

func awaitPublication(t *testing.T, description string, ready func() bool) {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	for !ready() {
		if time.Now().After(until) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPublishFailureWaitsForOperatorAfterRestart(t *testing.T) {
	const name = "Film.2000.1080p.BluRay-GRP.mkv"
	fixture := newPublisher(t, library.MediaMovie, name)
	ctx := t.Context()
	old, sub := fixture.oldRelease(t, "Current.mp4", "HDTV-720p", false)
	oldStat, err := os.Stat(old)
	pubCheck(t, err)
	names := publishGermanSource(t, fixture, name)
	video := fixture.inspect(t, names...)
	original := fixtureBytes(t, filepath.Join(fixture.downloads, name))
	// The wrapper stops a real encoder invocation at its process boundary. It runs
	// FFmpeg itself in both branches. No fabricated probe, output or preparation result.
	dir := t.TempDir()
	hold := filepath.Join(dir, "hold")
	attempts := filepath.Join(dir, "attempts")
	fail := filepath.Join(dir, "fail")
	wrapper := filepath.Join(dir, "encoder")
	writeImportFixture(t, hold, "")
	writeImportFixture(t, fail, "")
	encoder, err := exec.LookPath("ffmpeg")
	pubCheck(t, err)
	script := fmt.Sprintf("#!/bin/sh\necho start >> '%s'\nwhile test -e '%s'; do sleep 0.02; done\nif test -e '%s'; then exec '%s' -invalid_encoder_option \"$@\"; fi\nexec '%s' \"$@\"\n", attempts, hold, fail, encoder, encoder)
	pubCheck(t, os.WriteFile(wrapper, []byte(script), 0o700)) //nolint:gosec // Executable only by the fixture's owner.
	prep := transcoding.NewPreparer(ffprobe.New("ffprobe"), ffmpeg.New(wrapper))
	fixture.preparer = prep
	// Include an independently unmatched video so Retry's reason guard is exercised.
	other := "Film.1999.mp4"
	writeImportFixture(t, filepath.Join(fixture.downloads, other), "wrong-year")
	fixture.driver.manifest.Files = append(fixture.driver.manifest.Files, downloadclients.ManifestFile{Name: other, Priority: 1, Size: 10, Progress: 1})
	processed := make(chan error, 1)
	go func() { processed <- fixture.process(ctx, fixture.w, nil) }()
	awaitPublication(t, "encoder to start", func() bool { _, err := os.Stat(attempts); return err == nil })
	fixture.count(t, `SELECT count(*) FROM file_publications WHERE phase='staging'`, 1)
	contents, err := os.ReadDir(fixture.titlePath)
	pubCheck(t, err)
	if len(contents) != 2 || contents[0].Name() != filepath.Base(sub) || contents[1].Name() != filepath.Base(old) {
		t.Fatalf("in-progress title folder: %v", contents)
	}
	after, err := os.Stat(old)
	pubCheck(t, err)
	if !os.SameFile(oldStat, after) {
		t.Fatal("replaced old video during encode")
	}
	assertSourceBytes(t, sub, "old subtitle")
	pubCheck(t, os.Remove(hold))
	pubCheck(t, <-processed)
	fixture.count(t, `SELECT count(*) FROM media_files WHERE id=1 AND quality='HDTV-720p'`, 1)
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
	fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
	fixture.count(t, `SELECT count(*) FROM issues WHERE scope='1/torrent' AND source='downloads.import' AND reason='transcode_failed'`, 1)
	var issueID, unmatchedID int32
	pubCheck(t, fixture.pool.QueryRow(ctx, `SELECT id FROM issues WHERE reason='transcode_failed' AND subject=$1`, video.Source.Name).Scan(&issueID))
	pubCheck(t, fixture.pool.QueryRow(ctx, `SELECT id FROM issues WHERE reason='unmatched_file' AND subject=$1`, other).Scan(&unmatchedID))
	pubCheck(t, os.Remove(fail))
	fixture.stopQueue()
	fixture.worker.Close()
	fixture.Service = &Service{pool: fixture.pool, catalog: library.New(library.NewStore(fixture.pool), library.Dependencies{}), profiles: profiles.NewStore(fixture.pool), worker: transcoding.NewWorker(ctx), preparer: prep}
	t.Cleanup(fixture.worker.Close)
	pubCheck(t, fixture.catalog.RecoverPublications(ctx))
	fixture.startPublisherQueue(t)
	pubCheck(t, fixture.process(ctx, fixture.w, nil))
	assertSourceBytes(t, attempts, "start\n")
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
	if err := fixture.RetryImport(ctx, 1, "torrent", unmatchedID); !errors.Is(err, activity.ErrConflict) {
		t.Fatalf("retried unmatched issue: %v", err)
	}
	run, cancel := context.WithTimeout(ctx, 15*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); fixture.Run(run) }()
	t.Cleanup(func() { cancel(); <-done })
	pubCheck(t, fixture.RetryImport(run, 1, "torrent", issueID))
	awaitPublication(t, "retried import", func() bool {
		var cleared bool
		pubCheck(t, fixture.pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM issues WHERE id=$1) AND EXISTS(SELECT FROM history WHERE event='imported')`, issueID).Scan(&cleared))
		return cleared
	})
	assertSourceBytes(t, attempts, "start\nstart\n")
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 1)
	movie, err := fixture.catalog.GetMovie(ctx, 1)
	pubCheck(t, err)
	if movie.File == nil || movie.File.Path != filepath.Join(fixture.titlePath, "Film AAC.mp4") || movie.File.Snapshot == nil || movie.File.Snapshot.Tracks[1].Codec != "aac" {
		t.Fatalf("retry output: %+v", movie.File)
	}
	got := fixtureBytes(t, filepath.Join(fixture.downloads, name))
	if !bytes.Equal(got, original) {
		t.Fatal("retry changed seeding MKV")
	}
}

func TestPublishCannotRetireSeedingName(t *testing.T) {
	const name = "Film.2000.1080p.BluRay-GRP.mp4"
	fixture := newPublisher(t, library.MediaMovie, name)
	source, _ := fixture.oldRelease(t, name, "HDTV-720p", false)
	fixture.downloads = fixture.titlePath
	video := fixture.inspect(t, name)
	reason, err := fixture.publish(t.Context(), fixture.w, video)
	if reason != "import_failed" || err == nil {
		t.Fatalf("publish that retires the seeding source = %s, %v", reason, err)
	}
	pubCheck(t, video.Source.Validate())
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
	fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
}

func TestPublishRefusesUnownedVideoAndNonInventorySeason(t *testing.T) {
	for _, kind := range []library.MediaKind{library.MediaMovie, library.MediaSeries} {
		t.Run(string(kind), func(t *testing.T) {
			name := "Film.2000.1080p.BluRay.mp4"
			if kind == library.MediaSeries {
				name = "Show.S01E01.1080p.BluRay.mp4"
			}
			fixture := newPublisher(t, kind, name)
			if kind == library.MediaSeries {
				fixture.exec(t, `UPDATE trash_guide_indexes SET entries='{"Naming":{"season":{"default":"Extras"},"episodes.standard":{"default":"{Original Title}"}}}' WHERE media_kind='series'`)
			} else {
				writeImportFixture(t, filepath.Join(fixture.titlePath, "other.mkv"), "unmanaged")
			}
			encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
			video := fixture.inspect(t, name)
			reason, err := fixture.publish(t.Context(), fixture.w, video)
			if err == nil || reason != "import_failed" {
				t.Fatalf("publish = %s, %v", reason, err)
			}
			fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
			fixture.count(t, `SELECT count(*) FROM media_files`, 0)
			fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
			entries, err := os.ReadDir(fixture.titlePath)
			pubCheck(t, err)
			if kind == library.MediaMovie {
				if len(entries) != 1 {
					t.Fatalf("extra movie: %v", entries)
				}
				assertSourceBytes(t, filepath.Join(fixture.titlePath, "other.mkv"), "unmanaged")
			} else if len(entries) != 0 {
				t.Fatalf("installed in non-inventory season: %v", entries)
			}
		})
	}
}
