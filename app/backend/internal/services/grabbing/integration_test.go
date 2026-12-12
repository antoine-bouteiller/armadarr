package grabbing

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type localSource struct {
	fetches atomic.Int32
	release indexers.Release
}

func (s *localSource) List(context.Context) ([]indexers.Config, error) {
	return []indexers.Config{{ID: s.release.IndexerID, Name: "Fixture indexer", Enabled: true}}, nil
}

func (s *localSource) Search(context.Context, indexers.SearchKind, indexers.Tier, indexers.Query, indexers.Progress) (indexers.SearchResult, error) {
	return indexers.SearchResult{Releases: []indexers.Release{s.release}}, nil
}

func (s *localSource) Fetch(_ context.Context, release indexers.Release) (indexers.Torrent, error) {
	s.fetches.Add(1)
	return indexers.Torrent{Magnet: release.Magnet}, nil
}

type localDestination struct {
	client  downloadclients.Client
	session uuid.UUID
	adds    chan downloadclients.Addition
}

func (d localDestination) Session(int32) (downloadclients.Client, uuid.UUID, bool) {
	return d.client, d.session, true
}

func (d localDestination) AddIdentifiedToSession(_ context.Context, _ int32, _ uuid.UUID, addition downloadclients.Addition) (string, error) {
	d.adds <- addition
	return "", nil
}

func TestCorrectionRPCRecordsOnlyConfirmedEpisodes(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var seriesID int32
	const season = 1
	if err := pool.QueryRow(ctx, `
		WITH profile AS (
		  INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id)
		  VALUES ('series','HD',true,'[{"name":"WEBDL-1080p","allowed":true}]','WEBDL-1080p',0,0,1,'test-hd') RETURNING id
		), title AS (
		  INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,year,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at)
		  SELECT 500,600,'Fixture Show','fixtureshow',2020,'','en','en','continuing','standard','/series/show',true,id,now() FROM profile RETURNING id
		)
		INSERT INTO seasons (series_id,season_number,selected) SELECT id,$1,true FROM title RETURNING series_id`, season).Scan(&seriesID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview,aired_at)
		SELECT $1,$2,n,600+n,'Fixture episode','',CASE WHEN n = 3 THEN '2099-01-01 00:00Z'::timestamptz ELSE '2020-01-01 00:00Z'::timestamptz END
		FROM generate_series(1,3) AS numbers(n)`, seriesID, season); err != nil {
		t.Fatal(err)
	}
	var episodes []int32
	if err := pool.QueryRow(ctx, `SELECT array_agg(id ORDER BY episode_number) FROM episodes WHERE series_id=$1`, seriesID).Scan(&episodes); err != nil || len(episodes) != 3 {
		t.Fatalf("expected three fixture episodes: %v", err)
	}
	first, second, third := episodes[0], episodes[1], episodes[2]
	var clientID int32
	if err := pool.QueryRow(ctx, `INSERT INTO download_clients (name,kind,settings,enabled,is_default)
		VALUES ('Fixture client','qbittorrent','{"series_category":"tv"}',true,true) RETURNING id`).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	tracker := activity.NewStore(pool)
	session := uuid.New()
	if err := tracker.WithClient(ctx, clientID, func(locked *activity.Locked) error { return locked.Reconcile(ctx, session, "movies", "tv", nil, nil) }); err != nil {
		t.Fatal(err)
	}

	hash := strings.Repeat("ab", 20)
	source := &localSource{release: indexers.Release{IndexerID: 1, Title: "Unparseable.Release", Magnet: "magnet:?xt=urn:btih:" + hash, InfoHash: hash}}
	clients := downloadclients.NewStore(pool, nil)
	config, err := clients.Default(ctx)
	if err != nil {
		t.Fatal(err)
	}
	destination := localDestination{client: config, session: session, adds: make(chan downloadclients.Addition, 8)}
	client := localClient(t, New(core.New(pool, source, clients, destination, tracker)))
	search, err := collectSearch(ctx, client, &pb.SearchRequest{Target: &pb.SearchRequest_Season{Season: &pb.GrabSeasonTarget{SeriesId: seriesID, SeasonNumber: season}}})
	if err != nil || len(search.GetOffers()) != 1 || search.Offers[0].MatchesTarget || source.fetches.Load() != 0 {
		t.Fatalf("expected one unmatched offer without fetching: %v, %v", search, err)
	}
	row := search.Offers[0]
	request := &pb.GrabRequest{Handle: row.Handle, AcknowledgedReasons: row.Reasons}
	if _, err := client.Grab(ctx, request); connect.CodeOf(err) != connect.CodeInvalidArgument || source.fetches.Load() != 0 {
		t.Fatalf("grab without exact episodes fetched or returned the wrong error: %v", err)
	}
	request.Correction = &pb.GrabRequest_Episodes{Episodes: &pb.GrabEpisodeCorrection{EpisodeIds: []int32{second, third}}}
	// A caller cannot pre-acknowledge a reason before it has been returned for this handle.
	unaired := fmt.Sprintf("unaired (episode %d)", third)
	if slices.Contains(row.Reasons, unaired) {
		t.Fatal("initial search attributes an episode to an unmatched release")
	}
	request.AcknowledgedReasons = append(slices.Clone(row.Reasons), unaired)
	result, err := client.Grab(ctx, request)
	updated := result.GetUpdatedOffer()
	if err != nil || !slices.Contains(updated.GetReasons(), unaired) || !slices.Equal(updated.GetEpisodes().GetEpisodeIds(), []int32{second, third}) || source.fetches.Load() != 0 {
		t.Fatalf("expected updated reasons for only the corrected coverage, without fetching: %v, %v", result, err)
	}
	request.Handle, request.AcknowledgedReasons = updated.Handle, updated.Reasons
	result, err = client.Grab(ctx, request)
	if err != nil || result.GetDownloadId() != hash || source.fetches.Load() != 1 || len(destination.adds) != 1 {
		t.Fatalf("expected one client add for the selected release: %v, %v", result, err)
	}
	if add := <-destination.adds; add.Category != "tv" {
		t.Errorf("category = %q, want tv", add.Category)
	}
	var credited []int32
	if err := pool.QueryRow(ctx, `SELECT array_agg(episode_id ORDER BY episode_id) FROM history WHERE event='grabbed' AND download_id=$1`, hash).Scan(&credited); err != nil || !slices.Equal(credited, []int32{second, third}) {
		t.Fatalf("grab history = %v, want only %d and %d: %v", credited, second, third, err)
	}

	// For an episode search the adapter passes the searched episode and core checks its series.
	episodeHash := strings.Repeat("cd", 20)
	episodeSource := &localSource{release: indexers.Release{
		IndexerID: source.release.IndexerID, Title: "Another.Unknown.Release",
		Magnet: "magnet:?xt=urn:btih:" + episodeHash, InfoHash: episodeHash,
	}}
	episodeClient := localClient(t, New(core.New(pool, episodeSource, clients, destination, tracker)))
	episodeSearch, err := collectSearch(ctx, episodeClient, &pb.SearchRequest{Target: &pb.SearchRequest_EpisodeId{EpisodeId: first}})
	if err != nil || len(episodeSearch.GetOffers()) != 1 || episodeSearch.Offers[0].MatchesTarget {
		t.Fatalf("expected one unmatched episode offer: %v, %v", episodeSearch, err)
	}
	episodeRow := episodeSearch.Offers[0]
	episodeGrab := &pb.GrabRequest{
		Handle: episodeRow.Handle, AcknowledgedReasons: episodeRow.Reasons,
		Correction: &pb.GrabRequest_Episodes{Episodes: &pb.GrabEpisodeCorrection{EpisodeIds: []int32{first}}},
	}
	episodeResult, err := episodeClient.Grab(ctx, episodeGrab)
	if err != nil || episodeResult.GetDownloadId() != episodeHash || episodeSource.fetches.Load() != 1 || len(destination.adds) != 1 {
		t.Fatalf("expected one client add for the searched episode: %v, %v", episodeResult, err)
	}
	if err := pool.QueryRow(ctx, `SELECT array_agg(episode_id ORDER BY episode_id) FROM history WHERE event='grabbed' AND download_id=$1`, episodeHash).Scan(&credited); err != nil || !slices.Equal(credited, []int32{first}) {
		t.Fatalf("grab history = %v, want only %d: %v", credited, first, err)
	}
}
