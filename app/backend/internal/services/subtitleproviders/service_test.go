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
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"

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

func listProviders(t *testing.T, api armadarrv1connect.SubtitleProvidersServiceClient) []*pb.SubtitleProvider {
	t.Helper()
	listed, err := api.ListSubtitleProviders(t.Context(), &pb.ListSubtitleProvidersRequest{})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, listed)
	if len(listed.GetProviders()) != 2 {
		t.Fatalf("list = %v; want two built-ins", listed)
	}
	return listed.GetProviders()
}

func openSubtitlesSettings(useHash bool) *pb.SubtitleProviderSettings {
	return &pb.SubtitleProviderSettings{Kind: &pb.SubtitleProviderSettings_OpenSubtitlesCom{
		OpenSubtitlesCom: &pb.OpenSubtitlesComSettings{UseHash: useHash},
	}}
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
	listed := listProviders(t, api)
	id, otherID := listed[0].GetId(), listed[1].GetId()
	want := &pb.SubtitleProvider{
		Id: id, Kind: pb.SubtitleProviderKind_SUBTITLE_PROVIDER_KIND_OPEN_SUBTITLES_COM,
		Name: "OpenSubtitles.com", Settings: openSubtitlesSettings(true),
	}
	other := &pb.SubtitleProvider{Id: otherID, Kind: pb.SubtitleProviderKind_SUBTITLE_PROVIDER_KIND_GESTDOWN, Name: "Subvault"}
	if id == 0 || otherID == 0 || !proto.Equal(listed[0], want) || !proto.Equal(listed[1], other) {
		t.Fatalf("fresh list = %v", listed)
	}
	_, err = api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id, Enabled: new(true)})
	assertCredentialsRequired(t, err)
	_, err = api.TestSubtitleProvider(ctx, &pb.TestSubtitleProviderRequest{Id: id})
	assertCredentialsRequired(t, err)
	for _, req := range []*pb.UpdateSubtitleProviderRequest{
		{Id: otherID, Settings: openSubtitlesSettings(false)},
		{Id: id, Settings: &pb.SubtitleProviderSettings{}},
		{Id: id, CredentialChange: &pb.UpdateSubtitleProviderRequest_Credentials{Credentials: &pb.SubtitleProviderCredentials{
			ApiKey: fixtureAPIKey, Username: fixtureUsername, Password: " ",
		}}},
		{Id: otherID, CredentialChange: &pb.UpdateSubtitleProviderRequest_ClearCredentials{ClearCredentials: &emptypb.Empty{}}},
	} {
		if _, err := api.UpdateSubtitleProvider(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("invalid update = %v", err)
		}
	}
	assertUpdate := func(req *pb.UpdateSubtitleProviderRequest) {
		t.Helper()
		req.Id = id
		changed, err := api.UpdateSubtitleProvider(ctx, req)
		if err != nil || !proto.Equal(changed.GetProvider(), want) {
			t.Fatalf("update = %v, %v; want %v", changed, err, want)
		}
		assertNoProviderSecrets(t, changed)
	}
	want.HasCredentials, want.Username = true, fixtureUsername
	assertUpdate(&pb.UpdateSubtitleProviderRequest{CredentialChange: fixtureCredentials()})
	if listed := listProviders(t, api); !proto.Equal(listed[0], want) {
		t.Fatalf("list after saving = %v; want %v", listed[0], want)
	}
	want.Enabled = true
	assertUpdate(&pb.UpdateSubtitleProviderRequest{Enabled: new(true)})
	want.Settings = openSubtitlesSettings(false)
	assertUpdate(&pb.UpdateSubtitleProviderRequest{Settings: want.Settings})
	want.Enabled, want.HasCredentials, want.Username = false, false, ""
	assertUpdate(&pb.UpdateSubtitleProviderRequest{CredentialChange: &pb.UpdateSubtitleProviderRequest_ClearCredentials{ClearCredentials: &emptypb.Empty{}}})
	if listed := listProviders(t, api); !proto.Equal(listed[0], want) {
		t.Fatalf("list after clearing = %v; want %v", listed[0], want)
	}
	_, err = api.TestSubtitleProvider(ctx, &pb.TestSubtitleProviderRequest{Id: id})
	assertCredentialsRequired(t, err)
}

func assertCredentialsRequired(t *testing.T, err error) {
	t.Helper()
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || rpcerror.Detail(err).GetReason() != "subtitle_provider_credentials_required" {
		t.Fatalf("credentials precondition = %v", err)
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
	for _, marker := range []string{fixtureAPIKey, fixturePassword, fixtureToken} {
		if bytes.Contains(wire, []byte(marker)) {
			t.Fatal("provider response exposed a secret")
		}
	}
}

func fixtureCredentials() *pb.UpdateSubtitleProviderRequest_Credentials {
	return &pb.UpdateSubtitleProviderRequest_Credentials{Credentials: &pb.SubtitleProviderCredentials{
		ApiKey: fixtureAPIKey, Username: fixtureUsername, Password: fixturePassword,
	}}
}

func TestProviderStatsSelectRollingWindow(t *testing.T) {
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
	listed := listProviders(t, api)
	id, otherID := listed[0].GetId(), listed[1].GetId()
	if _, err := api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id, CredentialChange: fixtureCredentials()}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subtitle_provider_calls (subtitle_provider_id, occurred_at, kind, query, elapsed_ms, failure)
		SELECT $1, statement_timestamp() - age, kind::subtitle_provider_call_kind, '', elapsed_ms, failure::subtitle_provider_call_failure
		FROM (VALUES (interval '12 hours', 'automatic_search', 10, NULL), (interval '2 days', 'download', 20, NULL),
		             (interval '8 days', 'auth', 500, 'unauthorized'), (interval '31 days', 'interactive_search', 30, NULL),
		             (interval '91 days', 'test', 900, 'rate_limited')) AS seeded(age, kind, elapsed_ms, failure)`, id); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		days                          int32
		searches, downloads, failures int64
		mean                          time.Duration
	}{
		{1, 1, 0, 0, 10 * time.Millisecond},
		{7, 1, 1, 0, 15 * time.Millisecond},
		{30, 1, 1, 1, 15 * time.Millisecond},
		{90, 2, 1, 1, 20 * time.Millisecond},
	} {
		got, err := api.GetSubtitleProviderStats(ctx, &pb.GetSubtitleProviderStatsRequest{Days: tc.days})
		want := &pb.GetSubtitleProviderStatsResponse{Stats: []*pb.SubtitleProviderStats{
			{ProviderId: id, Searches: tc.searches, Downloads: tc.downloads, Failures: tc.failures, MeanResponse: durationpb.New(tc.mean)},
			{ProviderId: otherID, MeanResponse: durationpb.New(0)},
		}}
		if err != nil || !proto.Equal(got, want) {
			t.Fatalf("stats for %d days = %v, %v; want %v", tc.days, got, err, want)
		}
		assertNoProviderSecrets(t, got)
	}
	if _, err := api.GetSubtitleProviderStats(ctx, &pb.GetSubtitleProviderStatsRequest{Days: 14}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("stats for 14 days = %v", err)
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
	listed := listProviders(t, api)
	id := listed[0].GetId()
	if _, err := api.UpdateSubtitleProvider(ctx, &pb.UpdateSubtitleProviderRequest{Id: id, CredentialChange: fixtureCredentials()}); err != nil {
		t.Fatal(err)
	}
	outcome, err := api.TestSubtitleProvider(ctx, &pb.TestSubtitleProviderRequest{Id: id})
	if err != nil {
		t.Fatal(err)
	}
	assertNoProviderSecrets(t, outcome)
	if outcome.GetElapsed() == nil || outcome.GetFailure() != pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_UNAUTHORIZED {
		t.Fatal("test did not report the simulated refusal of the saved credentials")
	}
	var tests int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM subtitle_provider_calls
		WHERE subtitle_provider_id = $1 AND kind = 'test' AND failure = 'unauthorized'`, id).Scan(&tests); err != nil || tests != 1 {
		t.Fatalf("recorded test refusals = %d, err = %v; want 1", tests, err)
	}
	noAttempt, err := api.TestSubtitleProvider(ctx, &pb.TestSubtitleProviderRequest{Id: listed[1].GetId()})
	if err != nil || noAttempt.GetFailure() != pb.SubtitleProviderFailure_SUBTITLE_PROVIDER_FAILURE_INVALID_RESPONSE || noAttempt.GetElapsed() != nil {
		t.Fatalf("test with no registered driver = %v, %v", noAttempt, err)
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
