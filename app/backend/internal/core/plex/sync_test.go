package plex

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

const movieFolder = "/media/movies/A (2020) {tmdb-1}"

type scanFixture struct {
	*Domain
	catalog    *library.Library
	clock      time.Time
	mu         sync.Mutex
	calls      []string
	refreshing bool
}

func newScanFixture(t *testing.T, handler http.HandlerFunc) *scanFixture {
	t.Helper()
	fixture := &scanFixture{Domain: newDomain(t, "https://example.org"), clock: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	fixture.now = func() time.Time { return fixture.clock }
	fixture.catalog = library.New(library.NewStore(fixture.store.pool), library.Dependencies{})
	fixture.exec(t, `INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 VALUES ('movie','HD',true,'[]','DVD',0,0,0,'hd');
 INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 VALUES (1,'A','a','','fr','en','/media/movies/A (2020) {tmdb-1}','released',1,now())`)
	fixture.exec(t, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at) SELECT id,path||'/movie.mkv',1,$1,'DVD',1,$1 FROM movies`, fixture.clock.Add(-time.Minute))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		path := r.URL.Path
		fixture.calls = append(fixture.calls, path+r.URL.Query().Get("path"))
		if path == "/library/sections" {
			fmt.Fprintf(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie","refreshing":%t,"Location":[{"path":"/media/movies"}]},{"key":"2","type":"movie","Location":[{"path":"/media/kids"}]},{"key":"3","type":"show","Location":[{"path":"/media/tv"}]}]}}`, fixture.refreshing)
			return
		}
		if handler != nil {
			handler(w, r)
			return
		}
		if path == "/library/sections/1/all" {
			fmt.Fprint(w, `{"MediaContainer":{"size":0,"Metadata":[]}}`)
			return
		}
		if path != "/library/sections/1/refresh" {
			t.Errorf("unexpected request: %s", r.URL)
		}
	}))
	t.Cleanup(server.Close)
	must(t, fixture.store.save(t.Context(), linked(server.URL)))
	return fixture
}

func (fixture *scanFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := fixture.store.pool.Exec(t.Context(), sql, args...)
	must(t, err)
}

func (fixture *scanFixture) run(t *testing.T, after time.Duration, want ...string) {
	t.Helper()
	fixture.clock = fixture.clock.Add(after)
	must(t, fixture.sync(t.Context(), fixture.catalog))
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if !slices.Equal(fixture.calls, want) {
		t.Fatalf("%v: got %v, want %v", fixture.clock, fixture.calls, want)
	}
	fixture.calls = nil
}

func (fixture *scanFixture) count(t *testing.T, query string, want int) {
	t.Helper()
	var got int
	must(t, fixture.store.pool.QueryRow(t.Context(), query).Scan(&got))
	if got != want {
		t.Fatalf("%s = %d want %d", query, got, want)
	}
}

func TestMissingMovieWaitsForIndexAndRetriesHourly(t *testing.T) {
	fixture := newScanFixture(t, nil)
	const sections = "/library/sections"
	const scan = sections + "/1/refresh" + movieFolder
	const listing = sections + "/1/all"
	fixture.run(t, 0, sections, scan)
	fixture.run(t, 59*time.Second)
	fixture.mu.Lock()
	fixture.refreshing = true
	fixture.mu.Unlock()
	fixture.run(t, 61*time.Second, sections)
	fixture.mu.Lock()
	fixture.refreshing = false
	fixture.mu.Unlock()
	fixture.run(t, time.Minute, sections, listing)
	fixture.count(t, `SELECT count(*) FROM plex_items WHERE rating_key IS NULL AND checked_at IS NOT NULL`, 1)
	for range 4 {
		fixture.run(t, 15*time.Minute)
	}
	fixture.run(t, time.Second, sections, scan)
	fixture.run(t, 2*time.Minute, sections, listing)
	const missing = `SELECT count(*) FROM issues WHERE scope='movie/1' AND reason='plex_item_missing'`
	fixture.count(t, missing, 0)
	fixture.run(t, 24*time.Hour, sections, scan)
	fixture.run(t, 2*time.Minute, sections, listing)
	fixture.count(t, missing, 1)
	fixture.run(t, 61*time.Minute, sections, scan)
	fixture.count(t, missing, 1)
	fixture.exec(t, `DELETE FROM media_files`)
	fixture.run(t, 2*time.Minute)
	fixture.count(t, missing, 0)
}

func TestUncoveredRootWaitsAndDoesNotMatchPrefix(t *testing.T) {
	fixture := newScanFixture(t, nil)
	fixture.exec(t, `UPDATE movies SET path='/media/movies-4k/A'`)
	fixture.run(t, 0, "/library/sections")
	fixture.count(t, `SELECT count(*) FROM issues WHERE scope='movie/1' AND reason='plex_item_missing' AND params->>'path'='/media/movies-4k'`, 1)
	fixture.run(t, 15*time.Minute)
	fixture.run(t, 46*time.Minute, "/library/sections")
}

func TestMovedMovieDropsOldKeyAndPartsBeforeLookingInNewSection(t *testing.T) {
	fixture := newScanFixture(t, nil)
	fixture.exec(t, `INSERT INTO plex_items(movie_id,path,scanned_at,checked_at,rating_key) VALUES(1,'/media/kids/A',$1,$1,'old');`, fixture.clock.Add(-time.Hour))
	fixture.exec(t, `INSERT INTO plex_parts(media_file_id,path,size_bytes,modified_at,part_id,checked_at) SELECT id,path,size_bytes,modified_at,'part',modified_at FROM media_files`)
	fixture.run(t, 0, "/library/sections", "/library/sections/1/refresh"+movieFolder)
	fixture.count(t, "SELECT count(*) FROM plex_parts", 0)
	fixture.count(t, "SELECT count(*) FROM plex_items WHERE rating_key IS NULL AND checked_at IS NULL", 1)
	fixture.run(t, 2*time.Minute, "/library/sections", "/library/sections/1/all")
}

func TestRunCannotWriteAfterSelectionChanges(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	fixture := newScanFixture(t, func(_ http.ResponseWriter, _ *http.Request) { close(started); <-release })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fixture.sync(ctx, fixture.catalog) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("ended before scan: %v", err)
	case <-ctx.Done():
		close(release)
		t.Fatal(ctx.Err())
	}
	next := linked("http://second")
	next.Server.MachineIdentifier = "second"
	err := fixture.store.save(ctx, next)
	close(release)
	must(t, err)
	must(t, <-done)
	fixture.count(t, `SELECT count(*) FROM plex_items`, 0)
}

func TestJobsWithoutSelectedTargetAreIdle(t *testing.T) {
	fixture := newScanFixture(t, nil)
	ctx := t.Context()
	must(t, fixture.Unlink(ctx))
	for _, cfg := range []config{{}, {ClientIdentifier: "client", AccountToken: "token"}} {
		must(t, fixture.store.save(ctx, cfg))
		fixture.run(t, 0)
		must(t, fixture.verify(ctx, fixture.catalog))
		fixture.run(t, 0)
		fixture.count(t, "SELECT count(*) FROM plex_items", 0)
	}
}

func TestMissingEpisodeWaitsAnHourAndRaisesFileIssueAfterADay(t *testing.T) {
	fixture := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/sections/3/refresh":
		case "/library/metadata/42":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"42","Preferences":{"Setting":[{"id":"languageOverride","value":""}]}}]}}`)
		case "/library/metadata/42/allLeaves":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[]}}`)
		default:
			t.Errorf("unexpected call %s", r.URL)
		}
	})
	fixture.exec(t, `DELETE FROM movies;
 INSERT INTO quality_profiles (media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
 VALUES ('series','HD',true,'[]','DVD',0,0,0,'show');
 INSERT INTO series (tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
 VALUES (2,2,'Show','show','','fr','en','continuing','standard','/media/tv/Show',true,2,now())`)
	fixture.exec(t, `INSERT INTO plex_items(series_id,path,scanned_at,checked_at,rating_key) VALUES (1,'/media/tv/Show',$1,$1,'42')`, fixture.clock.Add(-time.Hour))
	fixture.exec(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES(1,'/media/tv/Show/E1.mkv',42,$1,'DVD',1,$1)`, fixture.clock.Add(-time.Minute))
	const sections = "/library/sections"
	const scan = sections + "/3/refresh/media/tv/Show"
	const show = "/library/metadata/42"
	fixture.run(t, 0, sections, scan)
	fixture.run(t, 2*time.Minute, sections, show, show+"/allLeaves")
	fixture.count(t, `SELECT count(*) FROM plex_parts WHERE part_id IS NULL AND audio_language IS NULL`, 1)
	for range 4 {
		fixture.run(t, 15*time.Minute)
	}
	fixture.run(t, time.Second, sections, scan)
	fixture.run(t, 2*time.Minute, sections, show, show+"/allLeaves")
	const issue = `SELECT count(*) FROM issues WHERE reason='plex_item_missing' AND scope='file/2' AND subject='/media/tv/Show/E1.mkv'`
	fixture.count(t, issue, 0)
	fixture.run(t, 24*time.Hour, sections, scan)
	fixture.run(t, 2*time.Minute, sections, show, show+"/allLeaves")
	fixture.count(t, issue, 1)
	fixture.exec(t, `DELETE FROM media_files`)
	fixture.run(t, 2*time.Minute)
	fixture.count(t, issue, 0)
}

func TestStreamDiscoveryRecoversWithoutLeavingATitleIssue(t *testing.T) {
	reads := 0
	fixture := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library/metadata/42" {
			t.Errorf("unexpected call %s", r.URL)
		}
		reads++
		if reads == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"42","Media":[{"Part":[{"id":123,"file":%q,"Stream":[{"id":11,"streamType":2,"languageCode":"fra","selected":true}]}]}]}]}}`, movieFolder+"/movie.mkv")
	})
	fixture.exec(t, `INSERT INTO plex_items(movie_id,path,scanned_at,checked_at,rating_key) SELECT id,path,$1,$1,'42' FROM movies`, fixture.clock.Add(-time.Minute))
	const sections = "/library/sections"
	const movie = "/library/metadata/42"
	fixture.run(t, 0, sections, movie)
	fixture.count(t, `SELECT count(*) FROM issues WHERE scope='movie/1' AND reason='plex_write_failed'`, 1)
	fixture.run(t, time.Minute, sections, movie, movie)
	fixture.count(t, `SELECT count(*) FROM issues`, 0)
	fixture.run(t, time.Minute)
}

func TestScanWaitStartsAtRequestNotAtStartOfLongRun(t *testing.T) {
	var elapsed atomic.Int64
	fixture := newScanFixture(t, func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/library/sections/1/refresh" {
			elapsed.Store(int64(5 * time.Minute))
			return
		}
		t.Errorf("unexpected request immediately after scan: %s", r.URL)
	})
	fixture.now = func() time.Time { return fixture.clock.Add(time.Duration(elapsed.Load())) }
	fixture.run(t, 0, "/library/sections", "/library/sections/1/refresh"+movieFolder)
	fixture.run(t, 10*time.Second)
}

func TestVerifyStillChecksLaterTitlesAfterAnItemReadFails(t *testing.T) {
	fixture := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/first":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/library/metadata/second":
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request: %s", r.URL)
		}
	})
	fixture.exec(t, `INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 VALUES (2,'B','b','','fr','en','/media/movies/B','released',1,now());
 INSERT INTO plex_items (movie_id,path,scanned_at,checked_at,rating_key) SELECT id,path,now(),now(),CASE id WHEN 1 THEN 'first' ELSE 'second' END FROM movies`)
	if err := fixture.verify(t.Context(), fixture.catalog); err == nil {
		t.Fatal("failed item read wasn't reported")
	}
	fixture.count(t, `SELECT count(*) FROM plex_items WHERE rating_key='first' AND checked_at IS NOT NULL`, 1)
	fixture.count(t, `SELECT count(*) FROM plex_items WHERE rating_key='second' AND checked_at IS NULL`, 1)
}

func TestRetiredMovieDoesNotBlockLaterScans(t *testing.T) {
	var fixture *scanFixture
	fixture = newScanFixture(t, func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == movieFolder {
			if _, err := fixture.store.pool.Exec(r.Context(), `DELETE FROM movies WHERE id=1`); err != nil {
				t.Error(err)
			}
		}
	})
	fixture.exec(t, `INSERT INTO movies (tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at)
 VALUES (2,'B','b','','fr','en','/media/movies/B','released',1,now());
 INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at) VALUES(2,'/media/movies/B/file.mp4',1,now(),'DVD',1,now())`)
	const sections = "/library/sections"
	const scan = sections + "/1/refresh"
	fixture.run(t, 0, sections, scan+movieFolder, scan+"/media/movies/B")
	fixture.count(t, "SELECT count(*) FROM plex_items WHERE movie_id=2", 1)
}

func TestMissingStreamPartAndFailedWriteRetryWithoutAdvancingState(t *testing.T) {
	reads, writes := 0, 0
	fixture := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/42":
			if !r.URL.Query().Has("includePreferences") {
				reads++
				if reads == 1 {
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"42"}]}}`)
					return
				}
			}
			fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"42","Media":[{"Part":[{"id":123,"file":%q,"Stream":[{"id":11,"streamType":2,"languageCode":"fra"}]}]}]}]}}`, movieFolder+"/movie.mkv")
		case "/library/parts/123":
			writes++
			if writes == 1 {
				w.WriteHeader(http.StatusBadGateway)
			}
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	fixture.exec(t, `INSERT INTO plex_items(movie_id,path,scanned_at,checked_at,rating_key) SELECT id,path,$1,$1,'42' FROM movies`, fixture.clock.Add(-time.Minute))
	const sections = "/library/sections"
	const movie = "/library/metadata/42"
	const part = "/library/parts/123"
	const issue = `SELECT count(*) FROM issues WHERE scope='file/1' AND reason='plex_write_failed' AND subject='/media/movies/A (2020) {tmdb-1}/movie.mkv'`
	fixture.run(t, 0, sections, movie, movie)
	fixture.count(t, issue, 1)
	fixture.count(t, "SELECT count(*) FROM plex_parts", 0)
	fixture.run(t, time.Minute, sections, movie, movie, part)
	fixture.count(t, issue, 1)
	fixture.count(t, "SELECT count(*) FROM plex_parts", 0)
	fixture.run(t, time.Minute, sections, movie, movie, part)
	fixture.count(t, issue, 0)
	fixture.count(t, "SELECT count(*) FROM plex_parts WHERE part_id='123'", 1)
	fixture.run(t, time.Minute)
}

func TestUnknownKeyDuringPartDiscoveryRetriesByGUID(t *testing.T) {
	fixture := newScanFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/old":
			w.WriteHeader(http.StatusNotFound)
		case "/library/sections/1/all":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"new","Guid":[{"id":"tmdb://1"}]}]}}`)
		case "/library/metadata/new":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"ratingKey":"new","Preferences":{"Setting":[{"id":"languageOverride","value":""}]}}]}}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	fixture.exec(t, `INSERT INTO plex_items(movie_id,path,scanned_at,checked_at,rating_key) SELECT id,path,$1,$1,'old' FROM movies`, fixture.clock.Add(-time.Minute))
	const sections = "/library/sections"
	const old = "/library/metadata/old"
	fixture.run(t, 0, sections, old)
	fixture.run(t, 15*time.Minute, sections, old, sections+"/1/all", "/library/metadata/new")
	fixture.count(t, `SELECT count(*) FROM plex_items WHERE rating_key='new' AND checked_at IS NOT NULL`, 1)
}
