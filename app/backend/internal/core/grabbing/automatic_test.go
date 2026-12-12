package grabbing

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const (
	automaticWrongRemake = "King.Kong.1933.1080p.BluRay.x264-GRP"
	automaticMovie       = "King.Kong.2005.1080p.BluRay.x264-GRP"
	automaticUpgrade     = "Oppenheimer.2023.1080p.BluRay.x264-GRP"
	automaticEpisode1    = "Show.S01E01.1080p.BluRay.x264-GRP"
	automaticEpisode2    = "Show.S01E02.1080p.BluRay.x264-GRP"
)

var (
	automaticMovieQuery = indexers.Query{
		MediaKind: indexers.Movie, Titles: []string{"King Kong", "Le Roi Kong"},
		Year: 2005, TMDBID: 200, IMDbID: "tt0360717",
	}
	automaticSeasonQuery = indexers.Query{
		MediaKind: indexers.Series, Titles: []string{"Show", "Another Show"},
		Year: 2020, TMDBID: 500, TVDBID: 600, IMDbID: "tt0060000", HasSeason: true, Season: 1,
	}
)

func TestSearchMissingRunNowKeepsDailyLocalSchedule(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `DELETE FROM episodes;
		INSERT INTO task_runs(name,started_at,finished_at,failures)
		VALUES ('grabbing.search_missing',now() + INTERVAL '2 days',now() + INTERVAL '2 days',0);`)
	fixture.source.searches = []automaticSearchStep{{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil}}
	manager := tasks.NewManager(tasks.NewStore(fixture.pool))
	fixture.domain.Register(manager)
	if !manager.Request("grabbing.search_missing") {
		t.Fatal("Run now could not find the missing-search job")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- manager.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("task manager shutdown: %v", err)
		}
	})
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		statuses, err := manager.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		status := statuses[0]
		if status.State == tasks.Idle && !status.FinishedAt.After(time.Now()) {
			if status.Failure != nil {
				t.Fatalf("Run now failed: %+v", status.Failure)
			}
			finished := status.FinishedAt.Local()
			next := time.Date(finished.Year(), finished.Month(), finished.Day(), 6, 0, 0, 0, time.Local)
			if !next.After(finished) {
				next = next.AddDate(0, 0, 1)
			}
			if !status.NextAt.Equal(next) {
				t.Fatalf("next run = %s, want %s", status.NextAt, next)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("Run now did not finish")
		case <-ticker.C:
		}
	}
	fixture.assertGrabbed(t, automaticMovie)
}

func TestSearchMissingQueriesOnlyUncoveredTargets(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (1,'/series/show/Show.S01E03.720p.HDTV.mkv',1,now(),'HDTV-720p',1,now());
		UPDATE episodes SET media_file_id = (SELECT id FROM media_files WHERE series_id = 1)
		WHERE series_id = 1 AND season_number = 1 AND episode_number = 3;`)
	season := automaticSeasonQuery
	episode2 := season
	episode2.Episode = 2
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticMovieQuery, []string{automaticWrongRemake}, nil},
		{indexers.Regular, season, []string{automaticEpisode1}, nil},
		{indexers.Regular, episode2, nil, indexers.ErrPrecondition},
		{indexers.LastResort, automaticMovieQuery, []string{automaticMovie}, nil},
		{indexers.LastResort, season, []string{automaticEpisode1}, nil},
		{indexers.LastResort, episode2, []string{automaticEpisode2}, nil},
	}
	fixture.source.onSearch = func() {
		if fixture.source.searched == 4 {
			fixture.assertFetched(t, automaticEpisode1)
			fixture.assertGrabbed(t, automaticEpisode1)
		}
	}
	if err := fixture.domain.searchMissing(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t, automaticEpisode1, automaticMovie, automaticEpisode2)
	fixture.assertGrabbed(t, automaticMovie, automaticEpisode1, automaticEpisode2)
}

func TestSearchMissingDoesNotEscalateFailedWinner(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.session.refuseID = fixture.source.release(automaticEpisode1).InfoHash
	fixture.exec(t, `UPDATE episodes SET aired_at = NULL WHERE season_number = 1 AND episode_number = 3`)
	season := automaticSeasonQuery
	episode2 := season
	episode2.Episode = 2
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil},
		{indexers.Regular, season, []string{automaticEpisode1}, nil},
		{indexers.Regular, episode2, nil, nil},
		{indexers.LastResort, season, []string{"Show.S01E01E02.1080p.BluRay.x264-PROPER"}, nil},
		{indexers.LastResort, episode2, []string{automaticEpisode2}, nil},
	}
	if err := fixture.domain.searchMissing(t.Context()); err == nil {
		t.Fatal("the selected regular submission failed without reporting an error")
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t, automaticEpisode1, automaticMovie, automaticEpisode2)
	fixture.assertGrabbed(t, automaticMovie, automaticEpisode2)
}

func TestSearchMissingStopsOnLocalReadErrorOrCancellation(t *testing.T) {
	for _, name := range []string{"storage", "cancellation"} {
		t.Run(name, func(t *testing.T) {
			fixture := newAutomaticFixture(t, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			readErr := errors.New("fixture indexer configuration read failed")
			want := errAutomaticStorage
			if name == "cancellation" {
				fixture.source.onSearch = cancel
				readErr = nil // even when the source returns a listing instead of ctx.Err()
				want = context.Canceled
			}
			fixture.source.searches = []automaticSearchStep{{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, readErr}}
			if err := fixture.domain.searchMissing(ctx); !errors.Is(err, want) {
				t.Fatalf("search = %v, want %v", err, want)
			}
			fixture.assertSearches(t)
			fixture.assertFetched(t)
			fixture.assertGrabbed(t)
		})
	}
}

func TestSearchMissingStopsWhenSelectionCannotReadDefault(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `UPDATE episodes SET aired_at = NULL WHERE season_number = 1 AND episode_number > 1;
		ALTER TABLE download_clients RENAME TO fixture_download_clients`)
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil},
		{indexers.Regular, automaticSeasonQuery, nil, nil},
	}
	if err := fixture.domain.searchMissing(t.Context()); !errors.Is(err, errAutomaticStorage) {
		t.Fatalf("search = %v, want storage error reading the default", err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
}

func TestSearchMissingDoesNotUpgradeFileAddedDuringSearch(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `DELETE FROM episodes`)
	fixture.source.onSearch = func() {
		fixture.exec(t, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
			VALUES (1,'/movies/king-kong/King.Kong.2005.720p.HDTV.mkv',1,now(),'HDTV-720p',1,now())`)
	}
	fixture.source.searches = []automaticSearchStep{{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil}}
	if err := fixture.domain.searchMissing(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
}

func TestAutomaticRSSUpgradesAndReplaysOnlyFailedSubmissions(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.source.fetchErrors = map[string]error{automaticMovie: errors.New("fixture fetch refused")}
	batch := []indexers.Release{fixture.source.release(automaticUpgrade), fixture.source.release(automaticMovie)}
	if err := fixture.domain.Evaluate(t.Context(), batch); err == nil {
		t.Fatal("RSS batch succeeded despite a selected release failing to submit")
	}
	fixture.assertFetched(t, automaticUpgrade, automaticMovie)
	fixture.assertGrabbed(t, automaticUpgrade)

	delete(fixture.source.fetchErrors, automaticMovie)
	if err := fixture.domain.Evaluate(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	fixture.assertFetched(t, automaticUpgrade, automaticMovie, automaticMovie)
	fixture.assertGrabbed(t, automaticMovie, automaticUpgrade)
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{fixture.source.release(automaticWrongRemake)}); err != nil {
		t.Fatalf("rejection-only batch: %v", err)
	}
	fixture.assertFetched(t, automaticUpgrade, automaticMovie, automaticMovie)
	fixture.assertSearches(t)
}

func TestAutomaticRSSRespectsInferredQueueReservation(t *testing.T) {
	fixture := newAutomaticFixture(t, true)
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{
		fixture.source.release(automaticMovie), fixture.source.release("King.Kong.2005.1080p.BluRay.x264-COMPETITOR"),
	}); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
}

func TestSearchMissingUsesEligibleMultiSeasonPackBeforeEpisodeQueries(t *testing.T) {
	const pack = "Show.S01+S03.1080p.BluRay.x264-GRP"
	for _, tc := range []struct {
		name     string
		change   string
		packWins bool
	}{
		{"all aired", "", true},
		{"aired exactly now", `UPDATE episodes SET aired_at = '2026-01-02 12:00Z' WHERE season_number = 3`, true},
		{"undated", `UPDATE episodes SET aired_at = NULL WHERE season_number = 3`, false},
		{"future", `UPDATE episodes SET aired_at = '2026-01-02 12:00:01Z' WHERE season_number = 3`, false},
		{"non-upgradeable file", `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
			VALUES (1,'/series/show/Show.S03E01.1080p.BluRay.mkv',1,now(),'Bluray-1080p',1,now());
			UPDATE episodes SET media_file_id = (SELECT id FROM media_files WHERE series_id = 1) WHERE season_number = 3`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newAutomaticFixture(t, false)
			fixture.exec(t, `DELETE FROM movies WHERE tmdb_id = 200;
				DELETE FROM episodes WHERE season_number = 1 AND episode_number = 3;
				WITH format AS (
					INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id) VALUES
					('series','Single',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"S01E"}}]','single'),
					('series','Pack',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"S01\\+S03"}}]','pack')
					RETURNING id, name
				)
				INSERT INTO quality_profile_scores(quality_profile_id,custom_format_id,score)
				SELECT 2,id,CASE WHEN name = 'Single' THEN 100 ELSE 20 END FROM format;
				UPDATE quality_profiles SET min_format_score = 10 WHERE id = 2;`)
			if tc.change != "" {
				fixture.exec(t, tc.change)
			}
			season := automaticSeasonQuery
			fixture.source.searches = []automaticSearchStep{{indexers.Regular, season, []string{pack, automaticEpisode1}, nil}}
			if !tc.packWins {
				episode2 := season
				episode2.Episode = 2
				fixture.source.searches = append(fixture.source.searches,
					automaticSearchStep{indexers.Regular, episode2, []string{automaticEpisode2}, nil})
			}
			if err := fixture.domain.searchMissing(t.Context()); err != nil {
				t.Fatal(err)
			}
			fixture.assertSearches(t)
			if tc.packWins {
				fixture.assertFetched(t, pack)
				fixture.assertGrabbed(t, pack, pack, pack)
			} else {
				fixture.assertFetched(t, automaticEpisode1, automaticEpisode2)
				fixture.assertGrabbed(t, automaticEpisode1, automaticEpisode2)
			}
			var coveredSeasons []int32
			var selected bool
			if err := fixture.pool.QueryRow(t.Context(), `SELECT
				(SELECT array_agg(DISTINCT e.season_number ORDER BY e.season_number) FROM history h
				 JOIN episodes e ON e.id = h.episode_id WHERE h.event = 'grabbed'),
				(SELECT selected FROM seasons WHERE series_id = 1 AND season_number = 3)`).Scan(&coveredSeasons, &selected); err != nil {
				t.Fatal(err)
			}
			want := []int32{1}
			if tc.packWins {
				want = []int32{1, 3}
			}
			if !reflect.DeepEqual(coveredSeasons, want) || selected {
				t.Fatalf("grabbed seasons %v (want %v), S03 selected = %t (want false)", coveredSeasons, want, selected)
			}
		})
	}
}

func TestSearchMissingStopsOnFetchStorageError(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `UPDATE episodes SET aired_at=NULL WHERE season_number=1 AND episode_number>1`)
	gap := automaticSeasonQuery
	gap.Episode = 1
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil},
		{indexers.Regular, automaticSeasonQuery, nil, nil},
		{indexers.Regular, gap, nil, nil},
	}
	reader := indexers.New(indexers.NewStore(fixture.pool, nil), nil, indexers.Clients{}, nil, nil)
	fixture.source.fetch = func(ctx context.Context, release indexers.Release) (indexers.Torrent, error) {
		fixture.exec(t, `ALTER TABLE indexers RENAME TO unavailable_indexers`)
		defer fixture.exec(t, `ALTER TABLE unavailable_indexers RENAME TO indexers`)
		return reader.Fetch(ctx, release)
	}
	if err := fixture.domain.searchMissing(t.Context()); !errors.Is(err, errAutomaticStorage) {
		t.Fatalf("search = %v, want storage error from Fetch", err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t, automaticMovie)
	fixture.assertGrabbed(t)
}

func TestSearchMissingKeepsSpecialSeasonInQueries(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `DELETE FROM movies; DELETE FROM seasons;
		INSERT INTO seasons VALUES (1,0,true);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES(1,0,1,600,'Special','','2026-01-01 00:00Z')`)
	season := automaticSeasonQuery
	season.Season = 0
	episode := season
	episode.Episode = 1
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, season, nil, nil},
		{indexers.Regular, episode, nil, nil},
		{indexers.LastResort, season, nil, nil},
		{indexers.LastResort, episode, nil, nil},
	}
	if err := fixture.domain.searchMissing(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
}

func TestSearchMissingReportsItemsLeftWithoutGrab(t *testing.T) {
	const show = "Show (2020) {tmdb-500} "
	t.Run("refused and unfound items, kept on a stopped run", func(t *testing.T) {
		fixture := newAutomaticFixture(t, false)
		fixture.session.refuseID = fixture.source.release(automaticEpisode1).InfoHash
		fixture.exec(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
			VALUES (1,'/series/show/Show.S01E03.720p.HDTV.mkv',1,now(),'HDTV-720p',1,now());
			UPDATE episodes SET media_file_id = (SELECT id FROM media_files WHERE series_id = 1)
			WHERE series_id = 1 AND season_number = 1 AND episode_number = 3;`)
		season := automaticSeasonQuery
		episode2 := season
		episode2.Episode = 2
		fixture.source.searches = []automaticSearchStep{
			{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil},
			{indexers.Regular, season, []string{automaticEpisode1}, nil},
			{indexers.Regular, episode2, nil, nil},
			{indexers.LastResort, season, nil, nil},
			{indexers.LastResort, episode2, nil, indexers.ErrPrecondition},
		}
		if err := fixture.domain.searchMissing(t.Context()); err == nil {
			t.Fatal("the refused submission was not reported")
		}
		fixture.assertSearches(t)
		fixture.assertGrabbed(t, automaticMovie)
		want := []string{show + "S01E01", show + "S01E02"}
		fixture.assertNothingGrabbed(t, want...)

		fixture.source.searched = 0
		fixture.source.searches = []automaticSearchStep{{indexers.Regular, automaticMovieQuery, nil, errors.New("fixture indexer configuration read failed")}}
		if err := fixture.domain.searchMissing(t.Context()); !errors.Is(err, errAutomaticStorage) {
			t.Fatalf("search = %v, want storage error", err)
		}
		fixture.assertNothingGrabbed(t, want...)
	})
	t.Run("item reserved by a tracked download", func(t *testing.T) {
		fixture := newAutomaticFixture(t, true)
		fixture.exec(t, `DELETE FROM episodes`)
		fixture.source.searches = []automaticSearchStep{
			{indexers.Regular, automaticMovieQuery, nil, nil},
			{indexers.LastResort, automaticMovieQuery, nil, nil},
		}
		if err := fixture.domain.searchMissing(t.Context()); err != nil {
			t.Fatal(err)
		}
		fixture.assertSearches(t)
		fixture.assertNothingGrabbed(t)
	})
}
