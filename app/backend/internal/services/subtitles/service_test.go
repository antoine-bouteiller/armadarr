package subtitles_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitles"
)

type domainStub struct {
	missing []core.MissingFile
	search  func(int32) ([]library.SubtitleFile, error)
	check   func(int32) (check.Result, error)
	review  func(int32, library.FileIdentity, bool) error
	delete  func(int32, library.FileIdentity) error
}

func (stub domainStub) ListMissing(context.Context) ([]core.MissingFile, error) {
	return stub.missing, nil
}

func (stub domainStub) Search(_ context.Context, id int32) ([]library.SubtitleFile, error) {
	return stub.search(id)
}

func (stub domainStub) Check(_ context.Context, id int32) (check.Result, error) {
	return stub.check(id)
}

func (stub domainStub) Review(_ context.Context, id int32, generation library.FileIdentity, accept bool) error {
	return stub.review(id, generation, accept)
}

func (stub domainStub) Delete(_ context.Context, id int32, generation library.FileIdentity) error {
	return stub.delete(id, generation)
}

type inProcessHTTP struct{ http.Handler }

func (h inProcessHTTP) Do(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func client(d domainStub) armadarrv1connect.SubtitlesServiceClient {
	server := connect.NewServer()
	subtitles.New(d).Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	transport := connecthttp.NewTransport(inProcessHTTP{mux}, "http://subtitles.test", connecthttp.WithSendCodec(connect.CodecNameJSON))
	return armadarrv1connect.NewSubtitlesServiceClient(connect.NewClient(transport))
}

func TestListMissingSubtitlesReturnsMovieAndEpisodeCardIdentifiers(t *testing.T) {
	api := client(domainStub{missing: []core.MissingFile{
		{Kind: library.MediaMovie, TMDBID: 503, MediaFileID: 8, Title: "Movie", Languages: []string{"en", "fr"}},
		{Kind: library.MediaSeries, TMDBID: 600, MediaFileID: 91, Title: "Series", Languages: []string{"en"}, SeasonNumber: 2, EpisodeNumber: 3},
	}})
	got, err := api.ListMissingSubtitles(t.Context(), &pb.ListMissingSubtitlesRequest{})
	want := &pb.ListMissingSubtitlesResponse{Files: []*pb.MissingSubtitle{
		{Kind: pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE, TmdbId: 503, MediaFileId: 8, Title: "Movie", Languages: []string{"en", "fr"}},
		{Kind: pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES, TmdbId: 600, MediaFileId: 91, Title: "Series", Languages: []string{"en"}, SeasonNumber: 2, EpisodeNumber: 3},
	}}
	if err != nil || !proto.Equal(got, want) {
		t.Fatalf("list missing = %v, %v; want %v", got, err, want)
	}
}

const (
	device = uint64(1<<63 + 73)
	inode  = uint64(9007199254740993)
	mtime  = int64(1700000000000000001)
)

func TestSearchSubtitlesReturnsWrittenSidecars(t *testing.T) {
	api := client(domainStub{search: func(id int32) ([]library.SubtitleFile, error) {
		if id != 42 {
			t.Fatalf("search media file = %d, want 42", id)
		}
		return []library.SubtitleFile{
			{
				ID: 19, Path: "/movie/X.fr.forced.srt", Language: "fr", Forced: true, HearingImpaired: true, Origin: "provider", Verdict: "inconclusive",
				Generation: &library.FileIdentity{Device: device, Inode: inode, SizeBytes: 1307, MTimeNS: mtime},
			},
			{ID: 20, Path: "/movie/X.en.srt", Language: "en", Origin: "provider", Verdict: "passed"},
		}, nil
	}})
	got, err := api.SearchSubtitles(t.Context(), &pb.SearchSubtitlesRequest{MediaFileId: 42})
	want := &pb.SearchSubtitlesResponse{SubtitleFiles: []*pb.LibrarySubtitleFile{
		{
			Id: 19, Path: "/movie/X.fr.forced.srt", Language: "fr", Forced: true, HearingImpaired: true, Origin: "provider", Verdict: "inconclusive",
			Generation: &pb.SubtitleGeneration{Device: device, Inode: inode, SizeBytes: 1307, MtimeNs: mtime},
		},
		{Id: 20, Path: "/movie/X.en.srt", Language: "en", Origin: "provider", Verdict: "passed"},
	}}
	if err != nil || !proto.Equal(got, want) {
		t.Fatalf("search = %v, %v; want %v", got, err, want)
	}
}

func TestCheckSubtitleDistinguishesVerdictFromError(t *testing.T) {
	api := client(domainStub{check: func(id int32) (check.Result, error) {
		switch id {
		case 19:
			return check.Result{Verdict: check.Invalid, Reason: "forced_shape"}, nil
		case 20:
			return check.Result{}, fmt.Errorf("sidecar: %w", library.ErrNotFound)
		case 22:
			return check.Result{}, check.ErrDetectorUnavailable
		case 21:
			return check.Result{Verdict: check.Passed}, errors.New("local checker failed with path /private/file")
		default:
			t.Fatalf("unexpected subtitle file ID %d", id)
			return check.Result{}, nil
		}
	}})
	got, err := api.CheckSubtitle(t.Context(), &pb.CheckSubtitleRequest{SubtitleFileId: 19})
	if err != nil || !proto.Equal(got, &pb.CheckSubtitleResponse{Verdict: "invalid", Reason: "forced_shape"}) {
		t.Fatalf("check = %v, %v; want invalid with checker reason", got, err)
	}
	for _, tc := range []struct {
		id     int32
		code   connect.Code
		reason string
	}{
		{id: 20, code: connect.CodeNotFound, reason: "library_item_not_found"},
		{id: 21, code: connect.CodeInternal},
		{id: 22, code: connect.CodeUnavailable, reason: "subtitle_timing_unavailable"},
	} {
		got, err := api.CheckSubtitle(t.Context(), &pb.CheckSubtitleRequest{SubtitleFileId: tc.id})
		if got != nil || connect.CodeOf(err) != tc.code || rpcerror.Detail(err).GetReason() != tc.reason {
			t.Errorf("check %d = %v, %v; want no verdict and %v (%q)", tc.id, got, err, tc.code, tc.reason)
		}
		if tc.code == connect.CodeInternal && err != nil && strings.Contains(err.Error(), "/private/file") {
			t.Errorf("check internal error exposed the local file path: %v", err)
		}
	}
}

func TestReviewSubtitleForwardsExplicitDecisionAndGeneration(t *testing.T) {
	for _, decision := range []struct {
		name   string
		accept bool
	}{
		{name: "accept", accept: true},
		{name: "reject", accept: false},
	} {
		t.Run(decision.name, func(t *testing.T) {
			var calls int
			api := client(domainStub{review: func(id int32, generation library.FileIdentity, accept bool) error {
				calls++
				want := library.FileIdentity{Device: device, Inode: inode, SizeBytes: 1307, MTimeNS: mtime}
				if id != 19 || generation != want || accept != decision.accept {
					t.Errorf("review = (%d, %+v, %v); want (19, %+v, %v)", id, generation, accept, want, decision.accept)
				}
				return nil
			}})
			_, err := api.ReviewSubtitle(t.Context(), &pb.ReviewSubtitleRequest{
				SubtitleFileId: 19, Generation: &pb.SubtitleGeneration{Device: device, Inode: inode, SizeBytes: 1307, MtimeNs: mtime}, Accept: &decision.accept,
			})
			if err != nil || calls != 1 {
				t.Fatalf("review = %v with %d domain calls; want success and one call", err, calls)
			}
		})
	}
}

func TestDeleteSubtitleForwardsGeneration(t *testing.T) {
	var calls int
	api := client(domainStub{delete: func(id int32, generation library.FileIdentity) error {
		calls++
		want := library.FileIdentity{Device: device, Inode: inode, SizeBytes: 1307, MTimeNS: mtime}
		if id != 19 || generation != want {
			t.Errorf("delete = (%d, %+v); want (19, %+v)", id, generation, want)
		}
		return nil
	}})
	_, err := api.DeleteSubtitle(t.Context(), &pb.DeleteSubtitleRequest{
		SubtitleFileId: 19, Generation: &pb.SubtitleGeneration{Device: device, Inode: inode, SizeBytes: 1307, MtimeNs: mtime},
	})
	if err != nil || calls != 1 {
		t.Fatalf("delete = %v with %d domain calls; want success and one call", err, calls)
	}
}

func TestSubtitleMutationsRejectIncompleteConfirmation(t *testing.T) {
	api := client(domainStub{
		review: func(int32, library.FileIdentity, bool) error {
			t.Error("review reached domain without complete confirmation")
			return nil
		},
		delete: func(int32, library.FileIdentity) error {
			t.Error("delete reached domain without generation")
			return nil
		},
	})
	ctx := t.Context()
	_, missingReviewGeneration := api.ReviewSubtitle(ctx, &pb.ReviewSubtitleRequest{SubtitleFileId: 19, Accept: new(false)})
	_, missingDecision := api.ReviewSubtitle(ctx, &pb.ReviewSubtitleRequest{
		SubtitleFileId: 19, Generation: &pb.SubtitleGeneration{Device: device, Inode: inode, SizeBytes: 1307, MtimeNs: mtime},
	})
	_, missingDeleteGeneration := api.DeleteSubtitle(ctx, &pb.DeleteSubtitleRequest{SubtitleFileId: 19})
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"review without generation", missingReviewGeneration},
		{"review without decision", missingDecision},
		{"delete without generation", missingDeleteGeneration},
	} {
		if connect.CodeOf(tc.err) != connect.CodeInvalidArgument || rpcerror.Detail(tc.err).GetReason() != "library_input_invalid" {
			t.Errorf("%s = %v; want invalid argument with library input reason", tc.name, tc.err)
		}
	}
}

func TestSubtitleMutationsReportStaleConfirmationAsConflict(t *testing.T) {
	stale := fmt.Errorf("subtitle inputs changed: %w", library.ErrFailedPrecondition)
	api := client(domainStub{
		review: func(int32, library.FileIdentity, bool) error { return stale },
		delete: func(int32, library.FileIdentity) error { return stale },
	})
	generation := &pb.SubtitleGeneration{Device: device, Inode: inode, SizeBytes: 1307, MtimeNs: mtime}
	_, reviewErr := api.ReviewSubtitle(t.Context(), &pb.ReviewSubtitleRequest{SubtitleFileId: 19, Generation: generation, Accept: new(true)})
	_, deleteErr := api.DeleteSubtitle(t.Context(), &pb.DeleteSubtitleRequest{SubtitleFileId: 19, Generation: generation})
	for _, err := range []error{reviewErr, deleteErr} {
		if connect.CodeOf(err) != connect.CodeFailedPrecondition || rpcerror.Detail(err).GetReason() != "library_state_conflict" {
			t.Errorf("stale mutation = %v; want failed precondition with library state conflict reason", err)
		}
	}
}
