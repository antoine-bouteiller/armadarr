package grabbing

import (
	"context"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/eztv"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const overlappingRelease = "Show.S01E02E03.German.1080p.BluRay.x264-GRP"

const overlappingMovie = `UPDATE movies SET title = 'Show S01E02E03', clean_title = 'shows01e02e03',
	year = NULL, original_language = 'de' WHERE id = 1;`

type selectionSources struct {
	releaseSources
	search func(context.Context, indexers.SearchKind, indexers.Tier, indexers.Query) (indexers.SearchResult, error)
}

func (s selectionSources) Search(ctx context.Context, kind indexers.SearchKind, tier indexers.Tier, query indexers.Query, _ indexers.Progress) (indexers.SearchResult, error) {
	return s.search(ctx, kind, tier, query)
}

func TestSearchMissingPreservesQueryKindThroughSubmission(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	// The TV title is cataloged but incomplete and not Missing. The same release
	// title also uniquely identifies the movie when only movies are admitted.
	fixture.exec(t, overlappingMovie+`DELETE FROM episodes;`)
	var tiers []indexers.Tier
	fixture.domain.sources = selectionSources{fixture.source, func(_ context.Context, kind indexers.SearchKind, tier indexers.Tier, query indexers.Query) (indexers.SearchResult, error) {
		if kind != indexers.Automatic || query.MediaKind != indexers.Movie {
			t.Fatalf("unexpected search: kind %v, query %+v", kind, query)
		}
		tiers = append(tiers, tier)
		if tier == indexers.Regular {
			return indexers.SearchResult{Releases: []indexers.Release{fixture.source.release(overlappingRelease)}}, nil
		}
		return indexers.SearchResult{}, nil
	}}
	if err := fixture.domain.searchMissing(t.Context()); err != nil {
		t.Fatal(err)
	}
	fixture.assertGrabbed(t, overlappingRelease)
	if len(tiers) != 1 || tiers[0] != indexers.Regular {
		t.Fatalf("searched tiers %v; the regular movie winner must prevent escalation", tiers)
	}
}

type rssSelectionSources struct {
	releaseSources
	metadata *indexers.Indexers
}

func (s rssSelectionSources) List(ctx context.Context) ([]indexers.Config, error) {
	return s.metadata.List(ctx)
}

func TestAutomaticRSSHonorsAdmittedSourceKinds(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, overlappingMovie+`DELETE FROM series; UPDATE indexers SET enabled = true WHERE kind = 'eztv';`)
	metadata := indexers.New(indexers.NewStore(fixture.pool, nil), []indexers.Driver{eztv.Driver{}}, indexers.Clients{}, nil, nil)
	fixture.domain.sources = rssSelectionSources{fixture.source, metadata}
	var eztvID int32
	if err := fixture.pool.QueryRow(t.Context(), `SELECT id FROM indexers WHERE kind = 'eztv'`).Scan(&eztvID); err != nil {
		t.Fatal(err)
	}
	release := fixture.source.release(overlappingRelease)
	seriesOnly := release
	seriesOnly.IndexerID = eztvID
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{seriesOnly}); err != nil {
		t.Fatal(err)
	}
	fixture.assertFetched(t)
	fixture.assertGrabbed(t)
	// The same name can credit the movie when source metadata is unavailable.
	if err := fixture.domain.Evaluate(t.Context(), []indexers.Release{release}); err != nil {
		t.Fatal(err)
	}
	fixture.assertGrabbed(t, overlappingRelease)
}

func TestSearchMissingKeepsTimeoutAcrossTiersAndAssessmentWorkflows(t *testing.T) {
	fixture := newAutomaticFixture(t, false)
	fixture.exec(t, `DELETE FROM movies; DELETE FROM episodes WHERE season_number = 1 AND episode_number = 3;
		WITH formats AS (
			INSERT INTO custom_formats(media_kind,name,include_in_rename,specifications,trash_id) VALUES
			('series','Pattern',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"^Show[.].*-(a|aa)+$"}}]','pattern'),
			('series','Clean',false,'[{"implementation":"ReleaseTitleSpecification","fields":{"value":"CLEAN"}}]','clean') RETURNING id
		) INSERT INTO quality_profile_scores SELECT 2,id,10 FROM formats;
		UPDATE quality_profiles SET min_format_score = 10 WHERE id = 2;`)
	bad := "Show.S01E01.1080p.BluRay.x264-" + strings.Repeat("a", 160) + "!"
	clean := "Show.S01E01E02.1080p.BluRay.x264-CLEAN"
	fixture.domain.sources = selectionSources{fixture.source, func(_ context.Context, kind indexers.SearchKind, tier indexers.Tier, query indexers.Query) (indexers.SearchResult, error) {
		var title string
		switch {
		case query.Episode != 0:
			return indexers.SearchResult{}, nil
		case kind == indexers.Interactive || tier == indexers.LastResort:
			title = clean
		default:
			title = bad
		}
		return indexers.SearchResult{Releases: []indexers.Release{fixture.source.release(title)}}, nil
	}}
	ctx := t.Context()
	if err := fixture.domain.searchMissing(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.assertGrabbed(t, clean, clean)
	store := tasks.NewStore(fixture.pool)
	issues, err := store.ListIssues(ctx, false)
	if err != nil || len(issues) != 1 || issues[0].Reason != "release_pattern_timeout" {
		t.Fatalf("after regular timeout and clean last resort: issues = %v, error = %v", issues, err)
	}
	season := int32(1)
	if _, err := fixture.domain.Interactive(ctx, Target{SeriesID: 1, Season: &season}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.domain.Evaluate(ctx, []indexers.Release{fixture.source.release(clean)}); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.ListIssues(ctx, false)
	if err != nil || len(remaining) != 1 || remaining[0].ID != issues[0].ID {
		t.Fatalf("clean interactive/RSS elsewhere replaced the Missing warning: %v, error = %v", remaining, err)
	}
}
