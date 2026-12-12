package grabbing

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

type listingFixture struct {
	offers  []indexers.Release
	queries []indexers.Query
	fetches int
	file    []byte
	onFetch func()
}

func (f *listingFixture) List(context.Context) ([]indexers.Config, error) {
	return []indexers.Config{{ID: 1, Name: "Source", Enabled: true}}, nil
}

func (f *listingFixture) Search(_ context.Context, _ indexers.SearchKind, _ indexers.Tier, query indexers.Query, _ indexers.Progress) (indexers.SearchResult, error) {
	f.queries = append(f.queries, query)
	return indexers.SearchResult{Releases: f.offers}, nil
}

func (f *listingFixture) Fetch(_ context.Context, release indexers.Release) (indexers.Torrent, error) {
	f.fetches++
	if f.onFetch != nil {
		f.onFetch()
	}
	if release.Magnet == "" {
		return indexers.Torrent{File: f.file}, nil
	}
	return indexers.Torrent{Magnet: release.Magnet}, nil
}

var fixtureSession = uuid.New()

type clientFixture struct {
	client  downloadclients.Client
	session uuid.UUID
	ids     []int32
	adds    []downloadclients.Addition
	err     error
}

func (f *clientFixture) Session(int32) (downloadclients.Client, uuid.UUID, bool) {
	return f.client, f.session, true
}

func (f *clientFixture) AddIdentifiedToSession(_ context.Context, id int32, _ uuid.UUID, a downloadclients.Addition) (string, error) {
	f.ids = append(f.ids, id)
	f.adds = append(f.adds, a)
	return "", f.err
}

func TestManualSubmissionRechecksBeforeFetching(t *testing.T) {
	ctx := t.Context()
	pool := submissionCatalog(t)
	domain, source, queue := submissionDomain(t, pool)
	release := submissionHashRelease(arrivalTitle, "a")
	hash := release.InfoHash
	source.offers = []indexers.Release{release}
	target := Target{MovieID: 1}
	rows, err := domain.Interactive(ctx, target, nil)
	if err != nil || len(rows) != 1 || !rows[0].MatchesTarget || len(rows[0].Reasons) != 0 || source.fetches != 0 {
		t.Fatalf("search rows=%+v error=%v fetches=%d", rows, err, source.fetches)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO release_blocklist(movie_id,info_hash,source_title,quality,message,blocked_at) VALUES(1,$1,'earlier listing','Unknown','removed',now())`, hash); err != nil {
		t.Fatal(err)
	}
	_, updated, err := domain.SubmitManual(ctx, target, release, nil, nil)
	if err != nil || updated == nil || !slices.Contains(updated.Reasons, "blocklisted") || source.fetches != 0 || len(queue.adds) != 0 {
		t.Fatalf("changed verdict: row=%+v error=%v calls=%d", updated, err, source.fetches)
	}
	id, _, err := domain.SubmitManual(ctx, target, release, updated.Reasons, nil)
	if err != nil || id != hash || len(queue.adds) != 1 || queue.adds[0].Category != "films" || queue.ids[0] != 1 {
		t.Fatalf("confirmed submission: id=%q error=%v calls=%d", id, err, len(queue.adds))
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE download_id=$1 AND event='grabbed' AND movie_id=1`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("grab history: count=%d error=%v", count, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM movies WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	_, _, err = domain.SubmitManual(ctx, target, release, updated.Reasons, nil)
	if !errors.Is(err, ErrTarget) || len(queue.adds) != 1 {
		t.Fatalf("deleted target: %v; adds=%d", err, len(queue.adds))
	}
}

func TestInteractiveSearchKeepsSpecialSeasonInQueries(t *testing.T) {
	pool := submissionCatalog(t)
	domain, source, _ := submissionDomain(t, pool)
	submissionSQL(t, pool, `INSERT INTO seasons VALUES (1,0,true);
		INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		VALUES(1,0,1,65,'Special','','2020-01-01')`)
	season := int32(0)
	for i, target := range []Target{{SeriesID: 1, Season: &season}, {EpisodeID: 5}} {
		if _, err := domain.Interactive(t.Context(), target, nil); err != nil {
			t.Fatal(err)
		}
		if query := source.queries[i]; !query.HasSeason || query.Season != 0 || query.Episode != i {
			t.Fatalf("specials query = %+v, want season 0 and episode %d", query, i)
		}
	}
}
