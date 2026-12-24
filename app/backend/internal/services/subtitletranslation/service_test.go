package subtitletranslation_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitletranslation"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const (
	gemini          = pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GEMINI
	googleTranslate = pb.TranslationProviderKind_TRANSLATION_PROVIDER_KIND_GOOGLE_TRANSLATE
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTranslationProvidersOverConnect(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	upstream := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}, nil
	})}
	server := connect.NewServer()
	subtitletranslation.New(translate.NewProviders(pool, settings.NewTranslationStore(pool, cipher), upstream)).Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	api := armadarrv1connect.NewSubtitleTranslationServiceClient(connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	const key = "synthetic-gemini-key"
	expect := func(want ...*pb.TranslationProvider) {
		t.Helper()
		listed, err := api.ListTranslationProviders(ctx, &pb.ListTranslationProvidersRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(listed, &pb.ListTranslationProvidersResponse{Providers: want}) {
			t.Fatalf("providers = %v; want %v", listed, want)
		}
	}
	update := func(req *pb.UpdateTranslationProviderRequest, want *pb.TranslationProvider) {
		t.Helper()
		result, err := api.UpdateTranslationProvider(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(result.GetProvider(), want) {
			t.Fatalf("updated provider = %v; want %v", result.GetProvider(), want)
		}
	}
	reject := func(err error, code connect.Code, reason string) {
		t.Helper()
		if connect.CodeOf(err) != code || rpcerror.Detail(err).GetReason() != reason || strings.Contains(err.Error(), key) {
			t.Fatalf("error = %v with reason %q; want %v with %q", err, rpcerror.Detail(err).GetReason(), code, reason)
		}
	}
	geminiView := &pb.TranslationProvider{Kind: gemini, Name: "Gemini"}
	googleView := &pb.TranslationProvider{Kind: googleTranslate, Name: "Google Translate"}
	expect(geminiView, googleView)

	_, err = api.UpdateTranslationProvider(ctx, &pb.UpdateTranslationProviderRequest{Kind: gemini, Enabled: new(true)})
	reject(err, connect.CodeFailedPrecondition, "translation_provider_credentials_required")
	_, err = api.TestTranslationProvider(ctx, &pb.TestTranslationProviderRequest{Kind: gemini})
	reject(err, connect.CodeFailedPrecondition, "translation_provider_credentials_required")

	geminiView.Model, geminiView.HasApiKey = "fixture-model", true
	update(&pb.UpdateTranslationProviderRequest{
		Kind: gemini, Model: new("fixture-model"), ApiKeyChange: &pb.UpdateTranslationProviderRequest_ApiKey{ApiKey: key},
	}, geminiView)
	googleView.Enabled = true
	update(&pb.UpdateTranslationProviderRequest{Kind: googleTranslate, Enabled: new(true)}, googleView)
	expect(geminiView, googleView)
	geminiView.Enabled = true
	update(&pb.UpdateTranslationProviderRequest{Kind: gemini, Enabled: new(true)}, geminiView)
	googleView.Enabled = false
	update(&pb.UpdateTranslationProviderRequest{Kind: googleTranslate, Enabled: new(false)}, googleView)
	expect(geminiView, googleView)

	for name, req := range map[string]*pb.UpdateTranslationProviderRequest{
		"unknown kind":           {Enabled: new(true)},
		"blank key":              {Kind: gemini, ApiKeyChange: &pb.UpdateTranslationProviderRequest_ApiKey{ApiKey: " "}},
		"blank model":            {Kind: gemini, Model: new("")},
		"Google Translate model": {Kind: googleTranslate, Model: new("fixture-model")},
		"Google Translate key":   {Kind: googleTranslate, ApiKeyChange: &pb.UpdateTranslationProviderRequest_ApiKey{ApiKey: key}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := api.UpdateTranslationProvider(t.Context(), req)
			reject(err, connect.CodeInvalidArgument, "translation_provider_configuration_invalid")
		})
	}
	expect(geminiView, googleView)

	geminiView.Enabled, geminiView.HasApiKey = false, false
	update(&pb.UpdateTranslationProviderRequest{
		Kind: gemini, ApiKeyChange: &pb.UpdateTranslationProviderRequest_ClearApiKey{ClearApiKey: &emptypb.Empty{}},
	}, geminiView)

	tested, err := api.TestTranslationProvider(ctx, &pb.TestTranslationProviderRequest{Kind: googleTranslate})
	if err != nil || tested.GetElapsed() == nil || tested.GetFailure() != pb.TranslationProviderFailure_TRANSLATION_PROVIDER_FAILURE_UNAUTHORIZED {
		t.Fatalf("test outcome = %v, %v; want a timed unauthorized failure", tested, err)
	}
	stats, err := api.GetTranslationProviderStats(ctx, &pb.GetTranslationProviderStatsRequest{Days: 7})
	if want := (&pb.GetTranslationProviderStatsResponse{Stats: []*pb.TranslationProviderStats{
		{Kind: gemini, MeanResponse: &durationpb.Duration{}},
		{Kind: googleTranslate, Failures: 1, MeanResponse: &durationpb.Duration{}},
	}}); err != nil || !proto.Equal(stats, want) {
		t.Fatalf("stats = %v, %v; want %v", stats, err, want)
	}
	_, err = api.GetTranslationProviderStats(ctx, &pb.GetTranslationProviderStatsRequest{Days: 14})
	reject(err, connect.CodeInvalidArgument, "translation_provider_stats_period_invalid")

	// An unreadable saved value must not be mistaken for an absent setting or echoed back.
	if _, err := pool.Exec(ctx, `UPDATE settings SET value = $1 WHERE key = 'subtitles.translation'`, "v1:"+key); err != nil {
		t.Fatal(err)
	}
	_, err = api.ListTranslationProviders(ctx, &pb.ListTranslationProvidersRequest{})
	if connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), key) {
		t.Fatal("want a sanitized internal error for an unreadable setting")
	}
}
