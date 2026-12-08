package indexers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestIndexerTestReportsFailureAndKeepsHistoryOnDisable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const secretURL = "https://site.example/torrent?passkey=unsafe" //nolint:gosec // synthetic credentialed URL
	driver := recentDriver{kind: core.Knaben, poll: func() ([]core.Release, error) {
		return nil, &core.Error{Failure: core.Blocked, Err: errors.New(secretURL)}
	}}
	db := dbtest.New(t)
	api := privateIndexerClient(t, newIndexerService(t, db, http.DefaultClient, driver))
	knaben := findIndexer(t, api, "Knaben")
	enabled, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: knaben.GetId(), Enabled: new(true)})
	requireSuccess(t, err)
	if row := enabled.GetIndexer(); !row.GetEnabled() || row.GetId() != knaben.GetId() {
		t.Fatalf("enable changed identity or did not enable: %v", row)
	}
	result, err := api.TestIndexer(ctx, &pb.TestIndexerRequest{Id: knaben.GetId()})
	requireSuccess(t, err)
	if result.GetFailure() != pb.IndexerFailure_INDEXER_FAILURE_BLOCKED || result.GetElapsed() == nil {
		t.Fatalf("test result = %v, want blocked with elapsed duration", result)
	}
	requireWireHides(t, result, secretURL)

	disabled, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: knaben.GetId(), Enabled: new(false)})
	requireSuccess(t, err)
	if row := disabled.GetIndexer(); row.GetEnabled() || row.GetId() != knaben.GetId() {
		t.Fatalf("disable changed identity or did not disable: %v", row)
	}
	pool, err := database.Open(ctx, db)
	requireSuccess(t, err)
	defer pool.Close()
	var count int
	requireSuccess(t, pool.QueryRow(ctx, `SELECT count(*) FROM indexer_calls WHERE indexer_id = $1 AND kind = 'test' AND failure = 'blocked'`, knaben.GetId()).Scan(&count))
	if count != 1 {
		t.Fatalf("persisted test call count = %d, want 1", count)
	}
}

func TestYggRebornPasskeyIsWriteOnlyAndRequired(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(logger) })
	ctx := t.Context()
	const passkey = "k-secret"
	driver := recentDriver{kind: core.YggReborn, poll: func() ([]core.Release, error) {
		return []core.Release{{Title: "Torrent", TorrentURL: "https://site.example/get/" + passkey}}, nil
	}}
	db := dbtest.New(t)
	api := privateIndexerClient(t, newIndexerService(t, db, http.DefaultClient, driver))
	id := findIndexer(t, api, "YggReborn").GetId()
	_, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Enabled: new(true)})
	requireCode(t, err, connect.CodeFailedPrecondition)
	_, err = api.TestIndexer(ctx, &pb.TestIndexerRequest{Id: id})
	requireCode(t, err, connect.CodeFailedPrecondition)

	saved, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, CredentialChange: &pb.UpdateIndexerRequest_Passkey{Passkey: passkey}})
	requireSuccess(t, err)
	if row := saved.GetIndexer(); row.GetEnabled() || !row.GetHasPasskey() {
		t.Fatalf("saving a passkey must keep the indexer disabled and report the presence of the secret: %v", row)
	}
	requireWireHides(t, saved, passkey)

	enabled, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Enabled: new(true)})
	requireSuccess(t, err)
	if row := enabled.GetIndexer(); !row.GetEnabled() || !row.GetHasPasskey() {
		t.Fatalf("enable must retain the passkey: %v", row)
	}
	result, err := api.TestIndexer(ctx, &pb.TestIndexerRequest{Id: id})
	requireSuccess(t, err)
	if result.GetFailure() != pb.IndexerFailure_INDEXER_FAILURE_UNSPECIFIED {
		t.Fatalf("test result = %v, want success", result)
	}
	requireWireHides(t, result, passkey, "site.example")

	pool, err := database.Open(ctx, db)
	requireSuccess(t, err)
	defer pool.Close()
	var persisted string
	requireSuccess(t, pool.QueryRow(ctx, `SELECT row_to_json(indexers)::text || COALESCE((
		SELECT json_agg(indexer_calls)::text FROM indexer_calls WHERE indexer_id = indexers.id), '')
		FROM indexers WHERE id = $1`, id).Scan(&persisted))
	if strings.Contains(persisted, passkey) || strings.Contains(persisted, "site.example") {
		t.Fatal("persistence contains the passkey or torrent URL in plaintext")
	}

	cleared, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, CredentialChange: &pb.UpdateIndexerRequest_ClearPasskey{ClearPasskey: &emptypb.Empty{}}})
	requireSuccess(t, err)
	if row := cleared.GetIndexer(); row.GetEnabled() || row.GetHasPasskey() {
		t.Fatalf("clearing the passkey must disable the indexer: %v", row)
	}
	if strings.Contains(logs.String(), passkey) || strings.Contains(logs.String(), "site.example") {
		t.Fatal("logging contains the passkey or torrent URL in plaintext")
	}
}

func TestIndexerTierAndRSSUpdatesPreserveOptionalPresence(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api := privateIndexerClient(t, newIndexerService(t, dbtest.New(t), http.DefaultClient))
	id := findIndexer(t, api, "Knaben").GetId()
	_, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Enabled: new(true), Rss: new(true)})
	requireSuccess(t, err)
	_, err = api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, LastResort: new(true), Rss: new(true)})
	requireCode(t, err, connect.CodeInvalidArgument)
	lastResort, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, LastResort: new(true)})
	requireSuccess(t, err)
	if row := lastResort.GetIndexer(); !row.GetLastResort() || row.GetRss() || !row.GetEnabled() {
		t.Fatalf("moving to last resort must clear RSS, not enabled: %v", row)
	}
	regular, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, LastResort: new(false)})
	requireSuccess(t, err)
	if row := regular.GetIndexer(); row.GetLastResort() || row.GetRss() || !row.GetEnabled() {
		t.Fatalf("moving to regular must leave RSS off and keep enabled: %v", row)
	}
}

func TestUpdateIndexerChecksSettingsKindEvenWhenShapesMatch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api := privateIndexerClient(t, newIndexerService(t, dbtest.New(t), http.DefaultClient))
	id := findIndexer(t, api, "EZTV").GetId()
	url := "https://mirror.example"
	_, err := api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Settings: &pb.IndexerSettings{
		Kind: &pb.IndexerSettings_LimeTorrents{LimeTorrents: &pb.LimeTorrentsSettings{Url: url}},
	}})
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = api.UpdateIndexer(ctx, &pb.UpdateIndexerRequest{Id: id, Settings: &pb.IndexerSettings{
		Kind: &pb.IndexerSettings_Eztv{Eztv: &pb.EztvSettings{Url: url}},
	}})
	requireSuccess(t, err)
	if got := findIndexer(t, api, "EZTV").GetSettings().GetEztv().GetUrl(); got != url {
		t.Fatalf("saved mirror URL = %q, want %q", got, url)
	}
}

func findIndexer(t *testing.T, api armadarrv1connect.IndexerServiceClient, name string) *pb.Indexer {
	t.Helper()
	res, err := api.ListIndexers(t.Context(), &pb.ListIndexersRequest{})
	requireSuccess(t, err)
	for _, row := range res.GetIndexers() {
		if row.GetName() == name {
			return row
		}
	}
	t.Fatalf("no indexer named %q", name)
	return nil
}

func requireWireHides(t *testing.T, msg proto.Message, forbidden ...string) {
	t.Helper()
	raw, err := protojson.Marshal(msg)
	requireSuccess(t, err)
	for _, value := range forbidden {
		if strings.Contains(string(raw), value) {
			t.Fatal("RPC response contains private upstream data")
		}
	}
}

type recentDriver struct {
	kind core.Kind
	poll func() ([]core.Release, error)
}

func (d recentDriver) Kind() core.Kind            { return d.kind }
func (recentDriver) MinInterval() time.Duration   { return 0 }
func (recentDriver) MediaKinds() []core.MediaKind { return []core.MediaKind{core.Movie} }
func (d recentDriver) Open(_, _ json.RawMessage, _ *http.Client) (core.Session, error) {
	return recentSession{poll: d.poll}, nil
}

type recentSession struct {
	core.Session
	poll func() ([]core.Release, error)
}

func (s recentSession) Recent(context.Context) ([]core.Release, error) { return s.poll() }
