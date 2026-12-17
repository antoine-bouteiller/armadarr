package subtitletranslation_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitletranslation"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func TestTranslationSettingsKeyPresenceOverConnect(t *testing.T) {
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
	server := connect.NewServer()
	subtitletranslation.New(settings.NewTranslationStore(pool, cipher)).Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	api := armadarrv1connect.NewSubtitleTranslationServiceClient(connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))

	const key = "synthetic-gemini-key"
	assertView := func(response proto.Message, got, want *pb.TranslationSettings) {
		t.Helper()
		wire, err := protojson.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(wire), key) {
			t.Fatal("translation response exposed the write-only key")
		}
		if !proto.Equal(got, want) {
			t.Fatal("unexpected translation settings view")
		}
	}
	get := func(want *pb.TranslationSettings) {
		t.Helper()
		result, err := api.GetTranslationSettings(ctx, &pb.GetTranslationSettingsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		assertView(result, result.GetSettings(), want)
	}
	update := func(req *pb.UpdateTranslationSettingsRequest, want *pb.TranslationSettings) {
		t.Helper()
		result, err := api.UpdateTranslationSettings(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		assertView(result, result.GetSettings(), want)
	}
	get(&pb.TranslationSettings{})
	update(&pb.UpdateTranslationSettingsRequest{
		GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "fixture-model", GeminiApiKey: new(key),
	}, &pb.TranslationSettings{GoogleWebPriority: 2, GeminiPriority: 1, GeminiModel: "fixture-model", GeminiApiKeySet: true})
	want := &pb.TranslationSettings{GoogleWebPriority: 1, GeminiPriority: 2, GeminiModel: "fixture-model", GeminiApiKeySet: true}
	update(&pb.UpdateTranslationSettingsRequest{GoogleWebPriority: 1, GeminiPriority: 2, GeminiModel: "fixture-model"}, want)
	get(want)

	for _, tc := range []struct {
		name string
		req  *pb.UpdateTranslationSettingsRequest
	}{
		{"negative priority", &pb.UpdateTranslationSettingsRequest{GoogleWebPriority: -1}},
		{"clear enabled key", &pb.UpdateTranslationSettingsRequest{GeminiPriority: 1, GeminiModel: "fixture-model", GeminiApiKey: new("")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := api.UpdateTranslationSettings(t.Context(), tc.req)
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("update code = %v; want invalid_argument", connect.CodeOf(err))
			}
			detail := rpcerror.Detail(err)
			if detail.GetReason() != "subtitle_translation_settings_invalid" || len(detail.GetParams()) != 0 || strings.Contains(err.Error(), key) {
				t.Fatal("want a sanitized translation validation detail")
			}
		})
		get(want)
	}

	want = &pb.TranslationSettings{GoogleWebPriority: 1}
	update(&pb.UpdateTranslationSettingsRequest{GoogleWebPriority: 1, GeminiApiKey: new("")}, want)
	get(want)

	// An unreadable saved value must not be mistaken for an absent setting or echoed back.
	if _, err := pool.Exec(ctx, `UPDATE settings SET value = $1 WHERE key = 'subtitles.translation'`, "v1:"+key); err != nil {
		t.Fatal(err)
	}
	_, err = api.GetTranslationSettings(ctx, &pb.GetTranslationSettingsRequest{})
	if connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), key) {
		t.Fatal("want a sanitized internal error for an unreadable setting")
	}
}
