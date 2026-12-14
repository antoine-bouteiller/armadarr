package downloads_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/google/uuid"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/downloads"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type staticDriver struct{ session downloadclients.Session }

func (d staticDriver) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }
func (d staticDriver) Open(_, _ json.RawMessage) (downloadclients.Session, error) {
	return d.session, nil
}

type itemSession struct {
	downloadclients.Session
	item downloadclients.Item
}

func (s itemSession) Poll(context.Context) ([]downloadclients.Item, error) {
	return []downloadclients.Item{s.item}, nil
}

func testStore(t *testing.T) *downloadclients.Store {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return downloadclients.NewStore(pool, cipher)
}

func serveDownloads(t *testing.T, store *downloadclients.Store, driver downloadclients.Driver) *connect.Client {
	t.Helper()
	drivers := []downloadclients.Driver{driver}
	queue := downloadclients.NewQueue(store, drivers, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- queue.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("queue shutdown: %v", err)
		}
	})
	select {
	case <-queue.Ready():
	case err := <-done:
		t.Fatalf("queue exited at startup: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("queue did not initialize")
	}

	server := connect.NewServer()
	downloads.New(store, queue, drivers).Register(server)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server, connecthttp.WithReadMaxBytes(12<<20))
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return connect.NewClient(connecthttp.NewTransport(httpServer.Client(), httpServer.URL))
}

func TestGetQueueEncodesDomainItem(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	added := time.Date(2026, 11, 30, 12, 5, 42, 123, time.UTC)
	domainItem := downloadclients.Item{
		ID: "item", Name: "example", Category: "tv", Status: downloadclients.Unknown, Message: "detail",
		Progress: 0.25, SizeBytes: 12 << 30, RemainingBytes: 9 << 30, DownloadSpeed: 1024,
		UploadSpeed: 512, Seeders: 30, ConnectedSeeders: 4, Leechers: 12, ConnectedLeechers: 2,
		ETA: 1500 * time.Millisecond, ContentPath: "/media/example", AddedAt: added,
	}
	api := armadarrv1connect.NewDownloadQueueServiceClient(serveDownloads(t, store, staticDriver{itemSession{item: domainItem}}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		res, err := api.GetQueue(ctx, &pb.GetQueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		queues := res.GetQueues()
		if len(queues) != 1 || queues[0].GetClientId() != client.ID {
			t.Fatalf("expected only client %d, got %v", client.ID, queues)
		}
		if items := queues[0].GetItems(); len(items) == 1 {
			got := items[0]
			if queues[0].GetState().GetStatus() != pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED ||
				got.GetId() != "item" || got.GetName() != "example" || got.GetCategory() != "tv" ||
				got.GetStatus() != pb.DownloadStatus_DOWNLOAD_STATUS_UNKNOWN || got.GetMessage() != "detail" ||
				got.GetProgress() != 0.25 || got.GetSizeBytes() != 12<<30 || got.GetRemainingBytes() != 9<<30 ||
				got.GetDownloadSpeed() != 1024 || got.GetUploadSpeed() != 512 ||
				got.GetSeeders() != 30 || got.GetConnectedSeeders() != 4 || got.GetLeechers() != 12 || got.GetConnectedLeechers() != 2 ||
				got.GetEta().AsDuration() != 1500*time.Millisecond ||
				got.GetContentPath() != "/media/example" || !got.GetAddedAt().AsTime().Equal(added) {
				t.Fatalf("unexpected queue: %v", queues[0])
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWatchQueueStreamsSpeedAndIncludesItInNewSnapshots(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	if _, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil); err != nil {
		t.Fatal(err)
	}
	const speed = 5_000_000_000
	api := armadarrv1connect.NewDownloadQueueServiceClient(serveDownloads(t, store, staticDriver{itemSession{item: downloadclients.Item{
		ID: "item", DownloadSpeed: speed,
	}}}))
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	for {
		res, err := api.GetQueue(ctx, &pb.GetQueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.GetQueues()) == 1 && res.GetQueues()[0].GetState().GetStatus() == pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	watch, err := api.WatchQueue(ctx, &pb.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	if first, err := watch.Receive(); err != nil || first.GetSnapshot() == nil {
		t.Fatalf("first message = %v, %v; want queue snapshot", first, err)
	}
	if next, err := watch.Receive(); err != nil || next.GetSpeedSampled().GetBytesPerSecond() != speed {
		t.Fatalf("next message = %v, %v; want speed sample of %d bytes/s", next, err, speed)
	}

	late, err := api.WatchQueue(ctx, &pb.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	first, err := late.Receive()
	history := first.GetSnapshot().GetSpeedHistory()
	if err != nil || len(history) == 0 || history[len(history)-1] != speed {
		t.Fatalf("new snapshot = %v, %v; want speed history ending in %d bytes/s", first, err, speed)
	}
}

type actionSession struct {
	downloadclients.Session
	added       chan downloadclients.Addition
	categoryErr error
}

func (actionSession) Poll(context.Context) ([]downloadclients.Item, error) { return nil, nil }

func (s actionSession) Add(_ context.Context, a downloadclients.Addition) error {
	s.added <- a
	return nil
}

func (s actionSession) Categories(context.Context) ([]string, error) {
	return nil, s.categoryErr
}

func TestAddDownloadForwardsFileAtSizeLimit(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	added := make(chan downloadclients.Addition, 1)
	api := armadarrv1connect.NewDownloadQueueServiceClient(serveDownloads(t, store, staticDriver{actionSession{added: added}}))
	file := make([]byte, 8<<20)
	file[0], file[len(file)-1] = 0xb1, 0x92
	if _, err := api.AddDownload(t.Context(), &pb.AddDownloadRequest{
		ClientId: client.ID, Category: "movies",
		Source: &pb.AddDownloadRequest_TorrentFile{TorrentFile: file},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-added:
		if !bytes.Equal(got.TorrentFile, file) || got.Magnet != "" || got.Category != "movies" {
			t.Fatalf("unexpected file addition: %d bytes, magnet %q, category %q", len(got.TorrentFile), got.Magnet, got.Category)
		}
	default:
		t.Fatal("session did not receive the addition")
	}
}

func TestDeleteDownloadsValidatesSessionIDAndPreservesClientErrors(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: false,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := armadarrv1connect.NewDownloadQueueServiceClient(serveDownloads(t, store, staticDriver{}))
	sessionID := uuid.NewString()
	for _, tc := range []struct {
		name      string
		clientID  int32
		sessionID string
		want      connect.Code
	}{
		{"malformed session ID", client.ID, "not a UUID", connect.CodeInvalidArgument},
		{"zero session ID", client.ID, uuid.Nil.String(), connect.CodeInvalidArgument},
		{"disabled client", client.ID, sessionID, connect.CodeUnavailable},
		{"unknown client", 999, sessionID, connect.CodeNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := api.DeleteDownloads(t.Context(), &pb.DeleteDownloadsRequest{
				ClientId: tc.clientID, SessionId: tc.sessionID, ItemIds: []string{"item"}, DeleteFiles: true,
			})
			if connect.CodeOf(err) != tc.want {
				t.Fatalf("DeleteDownloads: got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestListCategoriesMapsUpstreamTimeoutToUnavailable(t *testing.T) {
	t.Parallel()
	store := testStore(t)
	client, err := store.Create(t.Context(), downloadclients.Client{
		Name: "box", Kind: downloadclients.KindQbittorrent, Enabled: true,
		Settings: json.RawMessage(`{"url":"http://seedbox.test"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := armadarrv1connect.NewDownloadQueueServiceClient(serveDownloads(t, store, staticDriver{actionSession{
		categoryErr: &downloadclients.Error{Reason: downloadclients.Unreachable, Err: context.DeadlineExceeded},
	}}))
	_, err = api.ListCategories(t.Context(), &pb.ListCategoriesRequest{ClientId: client.ID})
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("ListCategories: got %v, want Unavailable for upstream timeout", err)
	}
	detail := rpcerror.Detail(err)
	if detail.GetReason() != "download_client_request_failed" || detail.GetParams()["error"] != context.DeadlineExceeded.Error() {
		t.Fatalf("ListCategories: upstream error detail = %v", detail)
	}
}
