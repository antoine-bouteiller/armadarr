package grabbing

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

func TestInteractiveDistinguishesOutagesFromEmptyAndPartialSearches(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	release := fixture.source.release(automaticMovie)
	failed := indexers.Outcome{IndexerID: 1, Failure: indexers.Unreachable}
	otherFailure := indexers.Outcome{IndexerID: 2, Failure: indexers.InvalidResponse}
	success := indexers.Outcome{IndexerID: 2}
	for _, tc := range []struct {
		name    string
		result  indexers.SearchResult
		search  error
		wantErr error
		count   int
	}{
		{name: "total outage", result: indexers.SearchResult{Outcomes: []indexers.Outcome{failed, otherFailure}}, wantErr: ErrSearchFailed},
		{name: "successful empty", result: indexers.SearchResult{Outcomes: []indexers.Outcome{failed, success}}},
		{name: "partial results", result: indexers.SearchResult{Outcomes: []indexers.Outcome{failed, success}, Releases: []indexers.Release{release}}, count: 1},
		{name: "no eligible sources", search: indexers.ErrPrecondition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture.domain.sources = selectionSources{fixture.source, func(context.Context, indexers.SearchKind, indexers.Tier, indexers.Query) (indexers.SearchResult, error) {
				return tc.result, tc.search
			}}
			offers, err := fixture.domain.Interactive(t.Context(), Target{MovieID: 1}, nil)
			if !errors.Is(err, tc.wantErr) || len(offers) != tc.count {
				t.Fatalf("got %d offers, error %v; want %d offers, error %v", len(offers), err, tc.count, tc.wantErr)
			}
			if tc.count > 0 && (!offers[0].MatchesTarget || offers[0].Release.Title != automaticMovie) {
				t.Fatalf("partial result was not preserved: %+v", offers[0])
			}
		})
	}
	fixture.assertFetched(t)
}

func TestInteractiveSuggestsNamedEpisodeInAnotherSeason(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.domain.sources = selectionSources{fixture.source, func(context.Context, indexers.SearchKind, indexers.Tier, indexers.Query) (indexers.SearchResult, error) {
		return indexers.SearchResult{Releases: []indexers.Release{fixture.source.release("Show.S02E01.1080p.BluRay.x264-GRP")}}, nil
	}}
	var episodeID int32
	ctx := t.Context()
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM episodes WHERE season_number = 2 AND episode_number = 1`).Scan(&episodeID); err != nil {
		t.Fatal(err)
	}
	season := int32(1)
	offers, err := fixture.domain.Interactive(ctx, Target{SeriesID: 1, Season: &season}, nil)
	if err != nil || len(offers) != 1 {
		t.Fatalf("interactive search = %v, %v", offers, err)
	}
	row := offers[0]
	if row.MatchesTarget || !slices.Contains(row.Reasons, "wrong_or_unmatched") || !slices.Equal(row.SuggestedEpisodeIDs, []int32{episodeID}) {
		t.Fatalf("wrong-season row = %+v; want explicit correction suggested for episode %d", row, episodeID)
	}
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
}

func TestAutomaticRSSUpgradesFolderParsedExistingEpisode(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,added_at)
		VALUES (1,'/series/show/Show.S01E01.720p.HDTV/clip.avi',1,now(),'HDTV-720p',1,now());
		UPDATE episodes SET media_file_id = (SELECT id FROM media_files WHERE series_id = 1) WHERE series_id = 1 AND season_number = 1 AND episode_number = 1;
		WITH formats AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id) VALUES
			('series','Existing single episode',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"^clip[.]avi$"}},{"implementation":"ReleaseTypeSpecification","fields":{"value":1}}]','existing-episode'),
			('series','Preferred title',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"GOOD"}}]','preferred-episode')
			RETURNING id, name
		) INSERT INTO quality_profile_scores SELECT 2,id,CASE WHEN name = 'Preferred title' THEN 30 ELSE -10 END FROM formats;`)
	const release = "Show.S01E01.GOOD.720p.HDTV.x264-GRP"
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{fixture.source.release(release)}); err != nil {
		t.Fatal(err)
	}
	// Only an old score below the zero cutoff can upgrade at the same rank and revision.
	fixture.assertGrabbed(t, release)
}

func TestAutomaticRSSScoresExistingMovieWithStoredQualityAndSceneEvidence(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,release_group,scene_name,added_at)
		VALUES (1,'/movies/king-kong/King Kong (2005).mkv',1,now(),'Remux-1080p',1,'STORED','King.Kong.2005.ORIGINAL.720p.WEB-DL.x264',now());
		UPDATE quality_profiles SET items = '[{"name":"Remux-1080p","allowed":true}]', cutoff = 'Remux-1080p' WHERE id = 1;
		WITH formats AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id) VALUES
			('movie','Old remux',false,'[
				{"implementation":"ReleaseTitleSpecification","fields":{"value":"ORIGINAL"}},
				{"implementation":"ReleaseGroupSpecification","fields":{"value":"^STORED$"}},
				{"implementation":"SourceSpecification","fields":{"value":9}},
				{"implementation":"ResolutionSpecification","fields":{"value":1080}},
				{"implementation":"QualityModifierSpecification","fields":{"value":5}}]','old-remux'),
			('movie','Preferred title',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"GOOD"}}]','preferred-movie')
			RETURNING id, name
		) INSERT INTO quality_profile_scores SELECT 1,id,CASE WHEN name = 'Preferred title' THEN 30 ELSE -10 END FROM formats;`)
	const release = "King.Kong.2005.GOOD.1080p.BluRay.REMUX.AVC-GRP"
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{fixture.source.release(release)}); err != nil {
		t.Fatal(err)
	}
	fixture.assertGrabbed(t, release)
}

func TestAutomaticRSSLeavesUnparsedExistingEpisodeAlone(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `INSERT INTO media_files(series_id,path,size_bytes,modified_at,quality,quality_revision,scene_name,added_at)
		VALUES (1,'/series/show/opaque/clip.avi',1,now(),'HDTV-720p',1,'video',now());
		UPDATE episodes SET media_file_id = (SELECT id FROM media_files WHERE series_id = 1) WHERE series_id = 1 AND season_number = 1 AND episode_number = 1;
		WITH format AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id)
			VALUES ('series','Single Episode',false,'[{"implementation":"ReleaseTypeSpecification","fields":{"value":1}}]','single-episode') RETURNING id
		) INSERT INTO quality_profile_scores SELECT 2,id,30 FROM format;
		UPDATE quality_profiles SET cutoff_format_score = 100 WHERE id = 2;`)
	const release = "Show.S01E01.720p.HDTV.x264-GRP"
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{fixture.source.release(release)}); err != nil {
		t.Fatal(err)
	}
	// Missing existing release-type evidence is not a confirmed old score of zero.
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
}
