package subtitleproviders_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitleproviders"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func serveProviders(t *testing.T, domain *providers.Providers) armadarrv1connect.SubtitleProvidersServiceClient {
	t.Helper()
	server := connect.NewServer()
	subtitleproviders.New(domain).Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return armadarrv1connect.NewSubtitleProvidersServiceClient(connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL)))
}

func TestProviderAccountUpdatesPreserveOptionalFieldsOverConnect(t *testing.T) {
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
	api := serveProviders(t, providers.New(providers.NewStore(pool, cipher), nil, providers.Clients{}))
	created, err := api.CreateSubtitleProvider(ctx, &pb.CreateSubtitleProviderRequest{
		Kind: "opensubtitlescom", Name: "Fixture account", Priority: 9, Enabled: true, UseHash: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	id := created.GetProvider().GetId()
	want := &pb.SubtitleProvider{Id: id, Kind: "opensubtitlescom", Name: "Fixture account", Priority: 9, Enabled: true, UseHash: true}
	if id == 0 || !proto.Equal(created.GetProvider(), want) {
		t.Fatal("create did not return the saved account")
	}
	changed, err := api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id, Priority: new(int32(5))})
	want.Priority = 5
	if err != nil || !proto.Equal(changed.GetProvider(), want) {
		t.Fatalf("priority-only edit did not preserve other fields: %v", err)
	}
	changed, err = api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{
		Id: id, Name: new("Renamed"), Enabled: new(false), UseHash: new(false),
	})
	want.Name, want.Enabled, want.UseHash = "Renamed", false, false
	if err != nil || !proto.Equal(changed.GetProvider(), want) {
		t.Fatalf("edit did not apply explicit false values: %v", err)
	}
	for _, tc := range []struct {
		name, kind string
		priority   int32
		code       connect.Code
		reason     string
	}{
		{"Renamed", "gestdown", 4, connect.CodeAlreadyExists, "subtitle_provider_name_taken"},
		{"Out of range", "gestdown", 51, connect.CodeInvalidArgument, "subtitle_provider_configuration_invalid"},
		{"Unknown kind", "unknown", 1, connect.CodeInvalidArgument, "subtitle_provider_configuration_invalid"},
	} {
		_, err := api.CreateSubtitleProvider(ctx, &pb.CreateSubtitleProviderRequest{Name: tc.name, Kind: tc.kind, Priority: tc.priority})
		if connect.CodeOf(err) != tc.code || rpcerror.Detail(err).GetReason() != tc.reason {
			t.Fatalf("create %s = %v; want %v with %s", tc.name, err, tc.code, tc.reason)
		}
	}
	if _, err := api.DeleteSubtitleProvider(ctx, &pb.DeleteSubtitleProviderRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	_, err = api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id})
	if connect.CodeOf(err) != connect.CodeNotFound || rpcerror.Detail(err).GetReason() != "subtitle_provider_not_found" {
		t.Fatalf("update after delete = %v; want not_found with provider detail", err)
	}
}

const (
	fixtureAPIKey   = "synthetic-provider-api-key"
	fixtureUsername = "synthetic-provider-user"
	fixturePassword = "synthetic-provider-password"
	fixtureToken    = "synthetic-provider-bearer-token"
)

func assertNoProviderSecrets(t *testing.T, response proto.Message) {
	t.Helper()
	wire, err := proto.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{fixtureAPIKey, fixtureUsername, fixturePassword, fixtureToken} {
		if bytes.Contains(wire, []byte(marker)) {
			t.Fatal("provider response exposed a secret")
		}
	}
}

func TestProviderListJoinsRollingStatsByAccount(t *testing.T) {
	ctx := t.Context()
	pool, err := database.Open(ctx, dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	domain := providers.New(providers.NewStore(pool, nil), nil, providers.Clients{})
	api := serveProviders(t, domain)
	first, err := domain.Create(ctx, providers.OpenSubtitlesCom, providers.Change{Name: new("Older account"), Priority: new(int32(10))})
	if err != nil {
		t.Fatal(err)
	}
	second, err := domain.Create(ctx, providers.Gestdown, providers.Change{Name: new("Newer account"), Priority: new(int32(1))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, elapsed_ms, failure)
		SELECT $1, statement_timestamp() - age, 'test', '', 0, failure::subtitle_provider_call_failure
		FROM (VALUES (interval '12 hours', NULL), (interval '2 days', 'blocked'),
		             (interval '8 days', NULL), (interval '31 days', 'unreachable'), (interval '91 days', NULL)) AS seeded(age, failure)`, first.ID); err != nil {
		t.Fatal(err)
	}

	listed, err := api.ListSubtitleProviders(ctx, &pb.ListSubtitleProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := &pb.ListSubtitleProvidersResponse{Providers: []*pb.SubtitleProvider{
		{Id: second.ID, Kind: "gestdown", Name: "Newer account", Priority: 1, Stats: []*pb.SubtitleProviderStats{
			{Days: 1}, {Days: 7}, {Days: 30}, {Days: 90},
		}},
		{Id: first.ID, Kind: "opensubtitlescom", Name: "Older account", Priority: 10, Stats: []*pb.SubtitleProviderStats{
			{Days: 1, Calls: 1}, {Days: 7, Calls: 2, Failures: 1}, {Days: 30, Calls: 3, Failures: 1}, {Days: 90, Calls: 4, Failures: 2},
		}},
	}}
	if !proto.Equal(listed, want) {
		t.Fatalf("list = %v; want %v", listed, want)
	}
}

func TestProviderTestUsesSavedCredentialsAndReturnsOnlyOutcome(t *testing.T) {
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
	api := serveProviders(t, providers.New(providers.NewStore(pool, cipher), []providers.Driver{testDriver{}}, providers.Clients{
		Direct: &http.Client{Transport: refusingTransport{}},
	}))
	created, err := api.CreateSubtitleProvider(ctx, &pb.CreateSubtitleProviderRequest{
		Kind: "opensubtitlescom", Name: "Fixture credentials", Priority: 3,
		Credentials: &pb.SubtitleProviderCredentials{ApiKey: fixtureAPIKey, Username: fixtureUsername, Password: fixturePassword},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, created)
	if !created.GetProvider().GetHasCredentials() {
		t.Fatal("create did not report saved credentials")
	}
	id := created.GetProvider().GetId()
	changed, err := api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id, Priority: new(int32(4))})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, changed)
	outcome, err := api.TestSubtitleProvider(ctx, &pb.TestSubtitleProviderRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, outcome)
	if !outcome.GetAttempted() || outcome.GetFailure() != "unauthorized" {
		t.Fatal("test did not report the simulated refusal of the saved credentials")
	}
	var tests int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM subtitle_provider_calls
		WHERE subtitle_provider_id = $1 AND kind = 'test' AND failure = 'unauthorized'`, id).Scan(&tests); err != nil || tests != 1 {
		t.Fatalf("recorded test refusals = %d, err = %v; want 1", tests, err)
	}
	listed, err := api.ListSubtitleProviders(ctx, &pb.ListSubtitleProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, listed)
	if accounts := listed.GetProviders(); len(accounts) != 1 || !accounts[0].GetHasCredentials() {
		t.Fatal("list did not report saved credentials")
	}
}

type testDriver struct{}

func (testDriver) Kind() providers.Kind              { return providers.OpenSubtitlesCom }
func (testDriver) MinInterval() time.Duration        { return 0 }
func (testDriver) MediaKinds() []providers.MediaKind { return nil }
func (testDriver) Open(_ json.RawMessage, raw json.RawMessage, client *http.Client) (providers.Session, error) {
	session := fixtureSession{client: client}
	if err := json.Unmarshal(raw, &session.credentials); err != nil {
		return nil, err
	}
	return session, nil
}

type fixtureSession struct {
	providers.Session // Only the saved-account Test operation is supported by this fixture.
	client            *http.Client
	credentials       providers.Credentials
}

func (s fixtureSession) Test(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://provider.invalid/test", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Api-Key", s.credentials.APIKey)
	req.SetBasicAuth(s.credentials.Username, s.credentials.Password)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

type refusingTransport struct{}

func (refusingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	username, password, ok := req.BasicAuth()
	if !ok || username != fixtureUsername || password != fixturePassword || req.Header.Get("Api-Key") != fixtureAPIKey {
		return nil, errors.New("saved provider credentials were not supplied")
	}
	return nil, &providers.Error{Failure: providers.Unauthorized, Err: errors.New(fixtureToken)}
}
