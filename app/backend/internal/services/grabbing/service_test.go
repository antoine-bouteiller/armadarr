package grabbing

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

type domainFixture struct {
	search func(core.Target) ([]core.Offer, error)
	grab   func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error)
}

func (d domainFixture) Interactive(_ context.Context, target core.Target) ([]core.Offer, error) {
	return d.search(target)
}

func (d domainFixture) SubmitManual(_ context.Context, target core.Target, release indexers.Release, reasons []string, correction *activity.Media) (string, *core.Offer, error) {
	return d.grab(target, release, reasons, correction)
}

func handler(service *Service) http.Handler {
	server := connect.NewServer()
	service.Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	return mux
}

func localClient(t *testing.T, service *Service) armadarrv1connect.GrabbingServiceClient {
	t.Helper()
	httpServer := httptest.NewServer(handler(service))
	t.Cleanup(httpServer.Close)
	return armadarrv1connect.NewGrabbingServiceClient(connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))
}

func TestSearchRPCExposesOnlyDisplayFields(t *testing.T) {
	const movieID = 7
	offer := core.Offer{
		Release: indexers.Release{
			Title: "Release", Seeders: 0, Leechers: -1, SizeBytes: 1024,
			TorrentURL: "https://fixture.invalid/torrent?passkey=secret", Magnet: "magnet:?xt=secret", DetailsURL: "https://fixture.invalid/secret", InfoHash: "secret",
		},
		IndexerName: "Indexer", AlsoListedBy: []string{"Mirror"}, Quality: "WEBDL-1080p", MatchesTarget: true,
		Media: activity.Media{MovieID: movieID}, Verdict: evaluation.Verdict{
			QualityAllowed: true,
			Score:          evaluation.Score{Known: true, MatchedFormats: []evaluation.MatchedFormat{{Name: "Format", Value: 0}}},
		},
	}
	service := New(domainFixture{search: func(target core.Target) ([]core.Offer, error) {
		if target.MovieID != movieID {
			t.Errorf("search target = %#v", target)
		}
		unsafe := offer
		unsafe.Release.Title = "Release with https://fixture.invalid/torrent?passkey=secret"
		unsafe.IndexerName = "Index secret"
		unsafe.AlsoListedBy = []string{"Mirror secret"}
		return []core.Offer{offer, unsafe}, nil
	}})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, armadarrv1connect.GrabbingServiceSearchProcedure, strings.NewReader(`{"movieId":7}`))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler(service).ServeHTTP(recorder, req)
	body := recorder.Body.String()
	if strings.Contains(body, "secret") || strings.Contains(body, "fixture.invalid") {
		t.Fatal("search response contains private source material")
	}
	var response pb.SearchResponse
	if err := protojson.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK || len(response.Offers) != 2 {
		t.Fatalf("search response: status=%d, offers=%d, err=%v", recorder.Code, len(response.Offers), err)
	}
	row := response.Offers[0]
	if row.Handle == "" || row.ReleaseTitle != "Release" || row.IndexerName != "Indexer" || row.Quality != "WEBDL-1080p" || row.GetSizeBytes() != 1024 || row.Seeders == nil || *row.Seeders != 0 || row.Leechers != nil || row.Score == nil || *row.Score != 0 || !row.MatchesTarget || !row.QualityAllowed || row.GetMovieId() != movieID || len(row.MatchedFormats) != 1 || row.MatchedFormats[0].Name != "Format" {
		t.Fatalf("unexpected row: %v", row)
	}
	if !slices.Equal(row.AlsoListedBy, []string{"Mirror"}) {
		t.Errorf("also listed by = %v; want [Mirror]", row.AlsoListedBy)
	}
	if row.Handle == response.Offers[1].Handle {
		t.Fatal("distinct offers share a handle")
	}
}

func movieSearch(id int32) *pb.SearchRequest {
	return &pb.SearchRequest{Target: &pb.SearchRequest_MovieId{MovieId: id}}
}

func TestGrabRPCRechecksWithOnlyAcknowledgedDisplayedReasons(t *testing.T) {
	const movieID = 11
	release := indexers.Release{IndexerID: 9, Title: "Fixture release", TorrentURL: "https://fixture.invalid/secret"}
	initial := core.Offer{Release: release, MatchesTarget: true, Reasons: []string{"quality_not_allowed"}}
	updated := initial
	updated.Release.TorrentURL = "https://fixture.invalid/not-the-cached-source"
	updated.Reasons = []string{"quality_not_allowed", "blocklisted"}
	var attempts atomic.Int32
	client := localClient(t, New(domainFixture{
		search: func(core.Target) ([]core.Offer, error) { return []core.Offer{initial}, nil },
		grab: func(target core.Target, received indexers.Release, ack []string, correction *activity.Media) (string, *core.Offer, error) {
			attempt := attempts.Add(1)
			if target.MovieID != movieID || !reflect.DeepEqual(received, release) || correction != nil {
				t.Error("Grab did not use the searched source and target")
			}
			if attempt == 1 {
				if !slices.Equal(ack, []string{"quality_not_allowed"}) {
					t.Errorf("first acknowledgement = %v", ack)
				}
				return "", &updated, nil
			}
			if !slices.Equal(ack, updated.Reasons) {
				t.Errorf("second acknowledgement = %v", ack)
			}
			return "queue-id", nil, nil
		},
	}))
	search, err := client.Search(t.Context(), movieSearch(movieID))
	if err != nil || len(search.GetOffers()) != 1 {
		t.Fatal("could not search for fixture offer", err)
	}
	firstHandle := search.Offers[0].Handle
	request := &pb.GrabRequest{Handle: firstHandle, AcknowledgedReasons: []string{"quality_not_allowed", "blocklisted", "quality_not_allowed"}}
	response, err := client.Grab(t.Context(), request)
	newRow := response.GetUpdatedOffer()
	if err != nil || response.GetDownloadId() != "" || newRow.GetHandle() == "" || newRow.GetHandle() == firstHandle || !slices.Equal(updated.Reasons, newRow.GetReasons()) {
		t.Fatalf("changed verdict = %v, %v", response, err)
	}
	if _, err := client.Grab(t.Context(), request); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("previous handle was still usable: %v", err)
	}
	request.Handle = newRow.Handle
	response, err = client.Grab(t.Context(), request)
	if err != nil || response.GetDownloadId() != "queue-id" {
		t.Fatalf("confirm = %v, %v", response, err)
	}
	if _, err := client.Grab(t.Context(), request); connect.CodeOf(err) != connect.CodeNotFound || attempts.Load() != 2 {
		t.Fatalf("successful handle was still usable: %v (%d attempts)", err, attempts.Load())
	}
}

func TestConcurrentGrabCannotReuseAnInFlightHandle(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	service := New(domainFixture{
		search: func(core.Target) ([]core.Offer, error) { return []core.Offer{{MatchesTarget: true}}, nil },
		grab: func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error) {
			if calls.Add(1) == 1 {
				close(entered)
				<-release
			}
			return "queue-id", nil, nil
		},
	})
	rows, err := service.Search(t.Context(), movieSearch(7))
	if err != nil || len(rows.GetOffers()) != 1 {
		t.Fatal("could not search for fixture offer", err)
	}
	request := &pb.GrabRequest{Handle: rows.Offers[0].Handle}
	done := make(chan error, 1)
	go func() {
		_, err := service.Grab(t.Context(), request)
		done <- err
	}()
	<-entered
	_, competing := service.Grab(t.Context(), request)
	close(release)
	if first := <-done; first != nil || connect.CodeOf(competing) != connect.CodeUnavailable || calls.Load() != 1 {
		t.Fatalf("competing grabs: first=%v, second=%v, downstream calls=%d", first, competing, calls.Load())
	}
}

func TestGrabRPCRequiresExactCorrection(t *testing.T) {
	const movieID, seriesID, episodeID, otherEpisodeID = 11, 13, 17, 19
	specials := int32(0)
	movie := func(id int32) *pb.GrabRequest {
		return &pb.GrabRequest{Correction: &pb.GrabRequest_MovieId{MovieId: id}}
	}
	episodes := func(ids ...int32) *pb.GrabRequest {
		return &pb.GrabRequest{Correction: &pb.GrabRequest_Episodes{Episodes: &pb.GrabEpisodeCorrection{EpisodeIds: ids}}}
	}
	for _, fixture := range []struct {
		name    string
		search  *pb.SearchRequest
		target  core.Target
		invalid []*pb.GrabRequest
		valid   *pb.GrabRequest
		media   activity.Media
	}{
		{"movie", movieSearch(movieID), core.Target{MovieID: movieID}, []*pb.GrabRequest{movie(seriesID)}, movie(movieID), activity.Media{MovieID: movieID}},
		{
			"specials", &pb.SearchRequest{Target: &pb.SearchRequest_Season{Season: &pb.GrabSeasonTarget{SeriesId: seriesID}}},
			core.Target{SeriesID: seriesID, Season: &specials},
			[]*pb.GrabRequest{episodes(), episodes(episodeID, episodeID)},
			episodes(episodeID, otherEpisodeID),
			activity.Media{SeriesID: seriesID, EpisodeIDs: []int32{episodeID, otherEpisodeID}},
		},
		{
			"episode", &pb.SearchRequest{Target: &pb.SearchRequest_EpisodeId{EpisodeId: episodeID}},
			core.Target{EpisodeID: episodeID},
			[]*pb.GrabRequest{episodes(otherEpisodeID), episodes(episodeID, otherEpisodeID)},
			episodes(episodeID),
			activity.Media{EpisodeIDs: []int32{episodeID}},
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var attempts atomic.Int32
			client := localClient(t, New(domainFixture{
				search: func(target core.Target) ([]core.Offer, error) {
					if !reflect.DeepEqual(target, fixture.target) {
						t.Error("Search did not pass the requested target")
					}
					return []core.Offer{{Reasons: []string{"wrong_or_unmatched"}}}, nil
				},
				grab: func(target core.Target, _ indexers.Release, _ []string, correction *activity.Media) (string, *core.Offer, error) {
					attempts.Add(1)
					if !reflect.DeepEqual(target, fixture.target) || correction == nil || !reflect.DeepEqual(*correction, fixture.media) {
						t.Errorf("manual submission target = %#v, correction = %#v", target, correction)
					}
					return "queue-id", nil, nil
				},
			}))
			search, err := client.Search(t.Context(), fixture.search)
			if err != nil || len(search.GetOffers()) != 1 {
				t.Fatal("could not search for fixture offer", err)
			}
			handle := search.Offers[0].Handle
			for _, request := range append([]*pb.GrabRequest{{}}, fixture.invalid...) {
				request.Handle = handle
				if _, err := client.Grab(t.Context(), request); connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Errorf("bad correction: %v", err)
				}
			}
			fixture.valid.Handle = handle
			if result, err := client.Grab(t.Context(), fixture.valid); err != nil || result.GetDownloadId() != "queue-id" || attempts.Load() != 1 {
				t.Fatalf("exact correction: %v, %v (%d attempts)", result, err, attempts.Load())
			}
		})
	}
}

func TestReplacementHandleExpiresAtOriginalDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		attempts := 0
		service := New(domainFixture{
			search: func(core.Target) ([]core.Offer, error) { return []core.Offer{{MatchesTarget: true}}, nil },
			grab: func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error) {
				attempts++
				return "", &core.Offer{MatchesTarget: true, Reasons: []string{"blocklisted"}}, nil
			},
		})
		search, err := service.Search(t.Context(), movieSearch(7))
		if err != nil || len(search.GetOffers()) != 1 {
			t.Fatal("could not search for fixture offer", err)
		}
		time.Sleep(29 * time.Minute)
		first, err := service.Grab(t.Context(), &pb.GrabRequest{Handle: search.Offers[0].Handle})
		if err != nil || first.GetUpdatedOffer().GetHandle() == "" {
			t.Fatalf("replacement = %v, %v", first, err)
		}
		time.Sleep(time.Minute)
		_, err = service.Grab(t.Context(), &pb.GrabRequest{Handle: first.GetUpdatedOffer().GetHandle(), AcknowledgedReasons: []string{"blocklisted"}})
		if connect.CodeOf(err) != connect.CodeNotFound || attempts != 1 {
			t.Fatalf("expired handle reached submission: %v (%d attempts)", err, attempts)
		}
	})
}

func TestNewSearchEvictsOldHandlesAtCapacity(t *testing.T) {
	offers := []core.Offer{{MatchesTarget: true}}
	service := New(domainFixture{
		search: func(core.Target) ([]core.Offer, error) { return offers, nil },
		grab: func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error) {
			t.Error("evicted handle reached submission")
			return "", nil, nil
		},
	})
	first, err := service.Search(t.Context(), movieSearch(7))
	if err != nil || len(first.GetOffers()) != 1 {
		t.Fatal("could not search for fixture offer", err)
	}
	offers = make([]core.Offer, maxHandles+1)
	search, err := service.Search(t.Context(), movieSearch(9))
	if err != nil || len(search.GetOffers()) != maxHandles || !search.GetTruncated() {
		t.Fatalf("oversized search did not publish a bounded batch: %d rows, truncated=%t, %v", len(search.GetOffers()), search.GetTruncated(), err)
	}
	if _, err := service.Grab(t.Context(), &pb.GrabRequest{Handle: first.Offers[0].Handle}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("old handle not evicted: %v", err)
	}
	for _, row := range []*pb.GrabOffer{search.Offers[0], search.Offers[len(search.Offers)-1]} {
		if _, err := service.Grab(t.Context(), &pb.GrabRequest{Handle: row.Handle}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("new search returned a stale handle: %v", err)
		}
	}
}

func TestSearchRPCReportsSourceOutageAsUnavailable(t *testing.T) {
	client := localClient(t, New(domainFixture{search: func(core.Target) ([]core.Offer, error) {
		return nil, core.ErrSearchFailed
	}}))
	_, err := client.Search(t.Context(), movieSearch(7))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("source outage: got %v, want Unavailable", err)
	}
}

func TestGrabRPCRequestsNewSearchForAnObsoleteCorrection(t *testing.T) {
	client := localClient(t, New(domainFixture{
		search: func(core.Target) ([]core.Offer, error) { return []core.Offer{{}}, nil },
		grab: func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error) {
			return "", nil, core.ErrCorrectionRequired
		},
	}))
	search, err := client.Search(t.Context(), movieSearch(7))
	if err != nil || len(search.GetOffers()) != 1 {
		t.Fatal("could not search for fixture offer", err)
	}
	_, err = client.Grab(t.Context(), &pb.GrabRequest{Handle: search.Offers[0].Handle, Correction: &pb.GrabRequest_MovieId{MovieId: 7}})
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("obsolete correction: got %v, want Aborted", err)
	}
}

func TestGrabRPCSanitizesOperationalErrors(t *testing.T) {
	const privateURL = "https://fixture.invalid/torrent?passkey=secret"
	detail, err := connectproto.NewErrorDetail(&pb.GrabOffer{ReleaseTitle: privateURL})
	if err != nil {
		t.Fatal(err)
	}
	downstream := connect.NewError(connect.CodeUnavailable, privateURL).WithCause(core.ErrUnavailable).WithDetail(detail)
	client := localClient(t, New(domainFixture{
		search: func(core.Target) ([]core.Offer, error) { return []core.Offer{{MatchesTarget: true}}, nil },
		grab: func(core.Target, indexers.Release, []string, *activity.Media) (string, *core.Offer, error) {
			return "", nil, downstream
		},
	}))
	result, err := client.Search(t.Context(), movieSearch(7))
	if err != nil || len(result.GetOffers()) != 1 {
		t.Fatal("could not search for fixture offer", err)
	}
	_, err = client.Grab(t.Context(), &pb.GrabRequest{Handle: result.Offers[0].Handle})
	var wireError *connect.Error
	if !errors.As(err, &wireError) || wireError.Code() != connect.CodeFailedPrecondition || strings.Contains(wireError.Message(), "secret") {
		t.Fatalf("Grab did not return a sanitized precondition error: %v", err)
	}
	localized := rpcerror.Detail(err)
	if len(wireError.Details()) != 1 || localized.GetReason() != "grab_destination_or_release_unavailable" || len(localized.GetParams()) != 0 {
		t.Fatalf("Grab should return only a safe localization detail, got %v", wireError.Details())
	}
}
