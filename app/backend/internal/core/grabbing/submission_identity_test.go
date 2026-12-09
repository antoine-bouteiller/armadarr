package grabbing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

type cancelOnAck struct {
	*clientFixture
	cancel context.CancelFunc
}

func (q cancelOnAck) AddIdentifiedToSession(context.Context, int32, uuid.UUID, downloadclients.Addition) (string, error) {
	q.cancel()
	return "", nil
}

func TestSubmissionCancellationAfterAcknowledgement(t *testing.T) {
	pool := submissionCatalog(t)
	domain, _, queue := submissionDomain(t, pool)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	domain.queue = cancelOnAck{queue, cancel}
	release := submissionHashRelease(unparseableTitle, "a")
	season := int32(1)
	id, updated, err := domain.SubmitManual(ctx, Target{SeriesID: 1, Season: &season}, release, []string{"wrong_or_unmatched", "quality_not_allowed", "score_unknown"}, &activity.Media{EpisodeIDs: []int32{2, 3}})
	if ctx.Err() == nil {
		t.Fatalf("never reached the acknowledgement: id=%q row=%+v err=%v", id, updated, err)
	}
	assertEpisodeHistory(t, pool, release.InfoHash, 2, 3)
	if err != nil || id != release.InfoHash {
		t.Fatalf("acknowledged grab: id=%q err=%v", id, err)
	}
}

func TestSeasonCorrectionUsesExactEpisodesOfSearchedSeries(t *testing.T) {
	pool := submissionCatalog(t)
	domain, _, queue := submissionDomain(t, pool)
	submissionSQL(t, pool, `INSERT INTO series(tmdb_id,tvdb_id,title,clean_title,overview,original_language,metadata_language,status,series_type,path,season_folder,quality_profile_id,added_at) VALUES(51,70,'Other','other','','en','en','continuing','standard','/series/other',true,2,now());
 INSERT INTO seasons VALUES(2,2,true);
 INSERT INTO episodes(series_id,season_number,episode_number,tvdb_id,title,overview) VALUES(2,2,1,72,'Foreign','');`)
	release := submissionHashRelease("Show.S02E01.1080p.BluRay.x264-GRP", "b")
	season := int32(1)
	target := Target{SeriesID: 1, Season: &season}
	reasons := []string{"wrong_or_unmatched"}
	for _, ids := range [][]int32{nil, {4, 4}, {4, 5}} {
		id, _, err := domain.SubmitManual(t.Context(), target, release, reasons, &activity.Media{EpisodeIDs: ids})
		if !errors.Is(err, ErrCorrectionRequired) || id != "" || len(queue.adds) != 0 {
			t.Fatalf("invalid correction %v: id=%q err=%v adds=%d", ids, id, err, len(queue.adds))
		}
	}
	id, updated, err := domain.SubmitManual(t.Context(), target, release, reasons, &activity.Media{EpisodeIDs: []int32{4}})
	if err != nil || updated != nil || id != release.InfoHash {
		t.Fatalf("same-series S02E01 from S01 search: id=%q row=%+v err=%v", id, updated, err)
	}
	assertEpisodeHistory(t, pool, release.InfoHash, 4)
}

const (
	hybridV1     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hybridV2     = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hybridMagnet = "magnet:?xt=urn:btih:" + hybridV1 + "&xt=urn:btmh:1220" + hybridV2
)

func hybridDomain(t *testing.T, handler http.Handler) (*Domain, *downloadclients.Queue) {
	t.Helper()
	pool := submissionCatalog(t)
	clients := downloadclients.NewStore(pool, nil)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	settings, err := json.Marshal(qbittorrent.Settings{URL: server.URL, MovieCategory: "films", SeriesCategory: "tv"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clients.Create(t.Context(), downloadclients.Client{Name: "test", Kind: downloadclients.KindQbittorrent, Settings: settings, Enabled: true}, nil); err != nil {
		t.Fatal(err)
	}
	queue := downloadclients.NewQueue(clients, []downloadclients.Driver{qbittorrent.Driver{}}, nil)
	tracker := activity.NewStore(pool)
	domain := New(pool, new(listingFixture), clients, queue, tracker)
	queue.SetActivity(tracker, domain.IdentifyPoll)
	runSubmissionQueue(t, queue, 1)
	return domain, queue
}

func TestHybridSubmissionRecordsActualQueueKey(t *testing.T) {
	for _, tc := range []struct{ name, addResponse, build string }{
		{"client returns its v1 ID", `{"added_torrent_ids":["` + hybridV1 + `"]}`, `{"libtorrent":"2.0.11.0"}`},
		{"legacy libtorrent 1 build", "Ok.", `{"libtorrent":"1.2.19.0"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/api/v2/sync/maindata", func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, `{"rid":1,"full_update":true,"torrents":{}}`)
			})
			mux.HandleFunc("/api/v2/torrents/add", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, tc.addResponse) })
			mux.HandleFunc("/api/v2/app/buildInfo", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, tc.build) })
			domain, _ := hybridDomain(t, mux)
			release := indexers.Release{IndexerID: 1, Title: episodePairTitle, Magnet: hybridMagnet}
			id, _, err := domain.SubmitManual(t.Context(), Target{EpisodeID: 2}, release, nil, nil)
			if err != nil || id != hybridV1 {
				t.Fatalf("accepted queue key=%q err=%v, want client's v1 key", id, err)
			}
			assertEpisodeHistory(t, domain.pool, hybridV1, 2, 3)
		})
	}
}

func TestRemovedHybridBlocksV1OnlyListing(t *testing.T) {
	var adds atomic.Int32
	var removed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/sync/maindata", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"rid":1,"full_update":true,"torrents":{}}`)
	})
	mux.HandleFunc("/api/v2/torrents/add", func(w http.ResponseWriter, _ *http.Request) {
		adds.Add(1)
		_, _ = io.WriteString(w, `{"added_torrent_ids":["`+hybridV2[:40]+`"]}`)
	})
	mux.HandleFunc("/api/v2/torrents/info", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("hashes"); got != hybridV2[:40] {
			t.Errorf("presence query hashes = %q, want %q", got, hybridV2[:40])
		}
		if adds.Load() == 0 || removed.Load() {
			_, _ = io.WriteString(w, `[]`)
		} else {
			_, _ = io.WriteString(w, `[{"hash":"`+hybridV2[:40]+`"}]`)
		}
	})
	mux.HandleFunc("/api/v2/torrents/delete", func(w http.ResponseWriter, _ *http.Request) {
		removed.Store(true)
		_, _ = io.WriteString(w, "Ok.")
	})
	domain, queue := hybridDomain(t, mux)
	ctx := t.Context()
	target := Target{MovieID: 1}
	hybrid := indexers.Release{IndexerID: 1, Title: arrivalTitle, Magnet: hybridMagnet}
	id, _, err := domain.SubmitManual(ctx, target, hybrid, nil, nil)
	if err != nil || id != hybridV2[:40] {
		t.Fatalf("hybrid add: id=%q err=%v", id, err)
	}
	client, session, _ := queue.Session(1)
	if err := queue.Delete(ctx, client.ID, session, []string{id}, false); err != nil {
		t.Fatal(err)
	}
	v1 := submissionHashRelease("Arrival.2016.720p.HDTV.x264-Other", "a")
	id, updated, err := domain.SubmitManual(ctx, target, v1, nil, nil)
	if err != nil || id != "" || updated == nil || !slices.Contains(updated.Reasons, blocklistedReason) || adds.Load() != 1 {
		t.Fatalf("v1-only listing after removal: id=%q row=%+v err=%v adds=%d", id, updated, err, adds.Load())
	}
}

func TestObservedHybridStopsAliasResubmission(t *testing.T) {
	for _, tc := range []struct{ name, key, category, magnet, lookup string }{
		{"managed under v1", hybridV1, "films", "magnet:?xt=urn:btmh:1220" + hybridV2, hybridV2[:40]},
		{"unmanaged under v2", hybridV2[:40], "other", "magnet:?xt=urn:btih:" + hybridV1, hybridV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var adds atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("/api/v2/sync/maindata", func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"rid": 1, "full_update": true, "torrents": map[string]any{tc.key: map[string]string{"name": arrivalTitle, "category": tc.category, "infohash_v1": hybridV1, "infohash_v2": hybridV2}}})
			})
			mux.HandleFunc("/api/v2/torrents/add", func(w http.ResponseWriter, _ *http.Request) { adds.Add(1); _, _ = io.WriteString(w, "Ok.") })
			domain, _ := hybridDomain(t, mux)
			ctx := t.Context()
			release := indexers.Release{IndexerID: 1, Title: arrivalTitle, Magnet: tc.magnet, InfoHash: tc.lookup}
			id, updated, err := domain.SubmitManual(ctx, Target{MovieID: 1}, release, nil, nil)
			if updated != nil || adds.Load() != 0 || tc.category == "films" && (err != nil || id != tc.key) || tc.category != "films" && (id != "" || !errors.Is(err, ErrSubmission)) {
				t.Fatalf("alias submission: id=%q row=%+v err=%v adds=%d", id, updated, err, adds.Load())
			}
			var count int
			if err := domain.pool.QueryRow(ctx, `SELECT count(*) FROM history WHERE event='grabbed'`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("presence is not ownership: grabbed=%d err=%v", count, err)
			}
		})
	}
}
