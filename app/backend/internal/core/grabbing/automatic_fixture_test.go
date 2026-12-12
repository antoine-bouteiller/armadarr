package grabbing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

type automaticFixture struct {
	pool    *pgxpool.Pool
	domain  *Domain
	source  *automaticSource
	session *automaticSession
}

func newAutomaticFixture(t *testing.T, reserved bool) *automaticFixture {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	fixture := &automaticFixture{pool: pool, source: &automaticSource{t: t}, session: &automaticSession{}}
	fixture.exec(t, `
		INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		VALUES ('movie','Automatic movies',true,'[{"name":"Bluray-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','Bluray-1080p',0,0,1,'automatic-movies'),
		       ('series','Automatic series',true,'[{"name":"Bluray-1080p","allowed":true},{"name":"HDTV-720p","allowed":true}]','Bluray-1080p',0,0,1,'automatic-series');
		INSERT INTO movies(tmdb_id,imdb_id,title,clean_title,year,overview,original_language,metadata_language,digital_release_on,path,minimum_availability,quality_profile_id,added_at)
		VALUES (200,'tt0360717','King Kong','kingkong',2005,'','en','en','2005-12-10','/movies/king-kong','released',1,now()),
		       (300,'tt0078748','Alien','alien',1979,'','en','en','2030-01-01','/movies/alien','released',1,now()),
		       (400,'tt15398776','Oppenheimer','oppenheimer',2023,'','en','en','2023-12-10','/movies/oppenheimer','released',1,now());
		INSERT INTO movie_alternate_titles(movie_id,clean_title,title) VALUES (1,'leroikong','Le Roi Kong');
		INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (3,'/movies/oppenheimer/Oppenheimer.2023.720p.HDTV.mkv',1,now(),'HDTV-720p',1,now());
		INSERT INTO series(tmdb_id,tvdb_id,imdb_id,title,clean_title,year,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		VALUES (500,600,'tt0060000','Show','show',2020,'','en','en','continuing','standard','/series/show',true,2,now());
		INSERT INTO series_alternate_titles(series_id,clean_title,title) VALUES (1,'anothershow','Another Show');
		INSERT INTO seasons VALUES (1,1,true),(1,2,false),(1,3,false);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES (1,1,1,601,'One','','2026-01-01 00:00Z'),(1,1,2,602,'Two','','2026-01-01 00:00Z'),(1,1,3,603,'Three','','2026-01-01 00:00Z'),
		       (1,2,1,611,'Other','','2026-01-01 00:00Z'),(1,3,1,621,'Final','','2026-01-01 00:00Z');
		INSERT INTO download_clients(name,kind,enabled,is_default,settings) VALUES ('Automatic fixture','qbittorrent',true,true,'{"movie_category":"movies","series_category":"tv"}');
		UPDATE indexers SET enabled = true WHERE id = 1;`)

	now := func() time.Time { return time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC) }
	gate := activity.NewStore(pool)
	clients := downloadclients.NewStore(pool, nil)
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{fixture.session}, nil)
	if reserved {
		fixture.session.items = append(fixture.session.items, downloadclients.Item{
			ID: fixture.source.release(automaticMovie).InfoHash, Name: automaticMovie, Category: "movies",
		})
	}
	fixture.domain = New(pool, fixture.source, clients, queue, gate)
	fixture.domain.now = now
	queue.SetActivity(gate, fixture.domain.IdentifyPoll)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan error, 1)
	_, events := queue.Subscribe(ctx)
	go func() { done <- queue.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("queue shutdown: %v", err)
		}
	})
	for {
		if views := queue.Snapshot(); len(views) == 1 && views[0].State.Status == downloadclients.Connected {
			if reserved && (len(views[0].Items) != 1 || views[0].Items[0].Link == nil) {
				t.Fatalf("fixture poll failed to link: %+v", views[0].Items)
			}
			return fixture
		}
		select {
		case _, ok := <-events:
			if !ok {
				t.Fatal("queue subscription ended before first poll")
			}
		case <-ctx.Done():
			t.Fatalf("fixture queue did not connect: %+v", queue.Snapshot())
		}
	}
}

func (f *automaticFixture) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func (f *automaticFixture) assertSearches(t *testing.T) {
	t.Helper()
	if f.source.searched != len(f.source.searches) {
		t.Fatalf("performed %d searches, want %d", f.source.searched, len(f.source.searches))
	}
}

func (f *automaticFixture) assertFetched(t *testing.T, want ...string) {
	t.Helper()
	if got := f.source.fetched; !slices.Equal(sortedTitles(got), sortedTitles(want)) {
		t.Fatalf("fetched %v, want %v", got, want)
	}
}

func (f *automaticFixture) assertGrabbed(t *testing.T, want ...string) {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT source_title FROM history WHERE event = 'grabbed' ORDER BY source_title`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatal(err)
		}
		got = append(got, title)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want = sortedTitles(want)
	if !slices.Equal(got, want) {
		t.Fatalf("grabbed history = %v, want %v", got, want)
	}
	f.session.mu.Lock()
	defer f.session.mu.Unlock()
	if n := len(slices.Compact(want)); f.session.added != n {
		t.Fatalf("client accepted %d additions, want %d", f.session.added, n)
	}
}

func sortedTitles(titles []string) []string {
	result := slices.Clone(titles)
	slices.Sort(result)
	return result
}

type automaticSearchStep struct {
	tier   indexers.Tier
	query  indexers.Query
	titles []string
	err    error
}

type automaticSource struct {
	t           *testing.T
	searches    []automaticSearchStep
	searched    int
	onSearch    func()
	fetchErrors map[string]error
	fetch       func(context.Context, indexers.Release) (indexers.Torrent, error)
	fetched     []string
}

func (s *automaticSource) Search(_ context.Context, kind indexers.SearchKind, tier indexers.Tier, query indexers.Query, _ indexers.Progress) (indexers.SearchResult, error) {
	i := s.searched
	s.searched++
	if i >= len(s.searches) {
		s.t.Errorf("unexpected search %d: tier %d, query %+v", i, tier, query)
		return indexers.SearchResult{}, indexers.ErrPrecondition
	}
	// Independent title searches in one tier can run in any order, before its episode gap searches.
	phase := s.searches[i:]
	if end := slices.IndexFunc(phase, func(step automaticSearchStep) bool {
		return step.tier != phase[0].tier || (step.query.Episode == 0) != (phase[0].query.Episode == 0)
	}); end >= 0 {
		phase = phase[:end]
	}
	match := slices.IndexFunc(phase, func(step automaticSearchStep) bool { return tier == step.tier && reflect.DeepEqual(query, step.query) })
	if kind != indexers.Automatic || match < 0 {
		s.t.Errorf("unexpected search %d in this phase: kind %d, tier %d, query %+v", i, kind, tier, query)
		return indexers.SearchResult{}, indexers.ErrPrecondition
	}
	phase[0], phase[match] = phase[match], phase[0]
	step := phase[0]
	if s.onSearch != nil {
		s.onSearch()
	}
	var result indexers.SearchResult
	for _, title := range step.titles {
		result.Releases = append(result.Releases, s.release(title))
	}
	return result, step.err
}

func (s *automaticSource) List(context.Context) ([]indexers.Config, error) {
	return []indexers.Config{{ID: 1, Kind: indexers.Knaben, Enabled: true, Name: "fixture"}}, nil
}

func (s *automaticSource) Fetch(ctx context.Context, release indexers.Release) (indexers.Torrent, error) {
	s.fetched = append(s.fetched, release.Title)
	if s.fetch != nil {
		return s.fetch(ctx, release)
	}
	if err := s.fetchErrors[release.Title]; err != nil {
		return indexers.Torrent{}, err
	}
	return indexers.Torrent{Magnet: "magnet:?xt=urn:btih:" + release.InfoHash}, nil
}

func (s *automaticSource) release(title string) indexers.Release {
	h := sha256.Sum256([]byte(title))
	return indexers.Release{IndexerID: 1, Title: title, InfoHash: fmt.Sprintf("%x", h[:20])}
}

type automaticSession struct {
	downloadclients.Session // the fixture exercises only Poll and Add
	mu                      sync.Mutex
	items                   []downloadclients.Item
	added                   int
	refuseID                string
}

func (s *automaticSession) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }

func (s *automaticSession) Open(_, _ json.RawMessage) (downloadclients.Session, error) { return s, nil }

func (s *automaticSession) Poll(context.Context) ([]downloadclients.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.items), nil
}

func (s *automaticSession) Add(_ context.Context, addition downloadclients.Addition) error {
	id, ok := strings.CutPrefix(addition.Magnet, "magnet:?xt=urn:btih:")
	if !ok {
		return errors.New("fixture expected a v1 magnet")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == s.refuseID {
		return &downloadclients.Error{Reason: downloadclients.Rejected, Err: errors.New("fixture refused the add")}
	}
	s.added++
	s.items = append(s.items, downloadclients.Item{ID: id, Category: addition.Category})
	return nil
}

func (f *automaticFixture) assertNothingGrabbed(t *testing.T, want ...string) {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT subject FROM issues
		WHERE source = 'grabbing.search_missing' AND scope = 'missing/nothing_grabbed' AND reason = 'nothing_grabbed' ORDER BY subject`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var subject string
		if err := rows.Scan(&subject); err != nil {
			t.Fatal(err)
		}
		got = append(got, subject)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, sortedTitles(want)) {
		t.Fatalf("nothing-grabbed issues = %v, want %v", got, want)
	}
}
