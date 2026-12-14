package grabbing

import (
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestSearchApprovedTargetsOnlyApprovedMovie(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	// Leave another released movie and the selected season Missing.
	fixture.exec(t, `UPDATE movies SET digital_release_on = '2025-01-01' WHERE tmdb_id = 300`)
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticMovieQuery, []string{automaticWrongRemake, "Alien.1979.1080p.BluRay.x264-GRP"}, nil},
		{indexers.LastResort, automaticMovieQuery, []string{"King.Kong.2005.720p.HDTV.x264-GRP", automaticMovie}, nil},
	}
	if err := fixture.domain.SearchApproved(t.Context(), ApprovedTitle{Kind: library.MediaMovie, LibraryID: 1}); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
	fixture.assertFetched(t, automaticMovie)
	fixture.assertGrabbed(t, automaticMovie)
}

func TestSearchApprovedScopesSeriesQueriesButAllowsExtraSeasonInPack(t *testing.T) {
	const pack = "Show.S01+S03.1080p.BluRay.x264-GRP"
	fixture := newAutomaticFixture(t, false)
	// S02 and a different show's S01 are Missing but not part of this approval. S03 is unselected.
	fixture.exec(t, `UPDATE seasons SET selected = true WHERE series_id = 1 AND season_number = 2;
		INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		VALUES (700,800,'Other Series','otherseries','','en','en','continuing','standard','/series/other',true,2,now());
		INSERT INTO seasons VALUES (2,1,true);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES (2,1,1,801,'One','','2026-01-01 00:00Z');`)
	fixture.source.searches = []automaticSearchStep{
		{indexers.Regular, automaticSeasonQuery, []string{
			automaticEpisode1, pack, "Show.S02.1080p.BluRay.x264-GRP", "Other.Series.S01.1080p.BluRay.x264-GRP",
		}, nil},
	}
	if err := fixture.domain.SearchApproved(t.Context(), ApprovedTitle{Kind: library.MediaSeries, LibraryID: 1, Seasons: []int32{1}}); err != nil {
		t.Fatal(err)
	}
	fixture.assertFetched(t, pack)
	fixture.assertSearches(t)
	fixture.assertGrabbed(t, pack, pack, pack, pack)
}

func TestSearchApprovedLeavesDailyIssuesIntact(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	ctx := t.Context()
	store := tasks.NewStore(fixture.pool)
	reporter := store.Reporter("grabbing.search_missing")
	if err := reporter.Reconcile(ctx, "missing/profile/1", []tasks.Issue{
		{Subject: "Pattern from another movie", Reason: "release_pattern_timeout"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := reporter.Reconcile(ctx, "missing/nothing_grabbed", []tasks.Issue{
		{Subject: "Show (2020) {tmdb-500} S01E01", Reason: "nothing_grabbed"},
		{Subject: "King Kong (2005) {tmdb-200}", Reason: "nothing_grabbed"},
	}); err != nil {
		t.Fatal(err)
	}
	before, err := store.ListIssues(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	fixture.source.searches = []automaticSearchStep{{indexers.Regular, automaticMovieQuery, []string{automaticMovie}, nil}}
	if err := fixture.domain.SearchApproved(ctx, ApprovedTitle{Kind: library.MediaMovie, LibraryID: 1}); err != nil {
		t.Fatal(err)
	}
	fixture.assertSearches(t)
	fixture.assertGrabbed(t, automaticMovie)
	after, err := store.ListIssues(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("daily issues changed: before %v, after %v", before, after)
	}
}
