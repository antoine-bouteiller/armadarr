package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

const testHash = "aa000000000000000000000000000000000000aa"

type downloadClients struct {
	clients armadarrv1connect.DownloadClientServiceClient
	queue   armadarrv1connect.DownloadQueueServiceClient
	issues  armadarrv1connect.IssueServiceClient
}

func startDownloads(t *testing.T, db config.Postgres, key string, options ...connecthttp.Option) (downloadClients, func()) {
	t.Helper()
	vars := databaseEnv(db)
	vars["ARMADARR_DEV_LISTEN"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	vars["ARMADARR_ENCRYPTION_KEY"] = key
	vars["GOMEMLIMIT"] = "off"
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- runWithGuide(ctx, func(name string) string { return vars[name] }, emptyTestGuide) }()
	client := connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+vars["ARMADARR_DEV_LISTEN"]+"/api", options...))
	waitHealthy(t, armadarrv1connect.NewHealthServiceClient(client), done)
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("stop server: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	t.Cleanup(stop)
	return downloadClients{
		clients: armadarrv1connect.NewDownloadClientServiceClient(client),
		queue:   armadarrv1connect.NewDownloadQueueServiceClient(client),
		issues:  armadarrv1connect.NewIssueServiceClient(client),
	}, stop
}

func TestDownloadRPCsRejectUnknownClientIDs(t *testing.T) {
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	for _, id := range []int32{0, 999} {
		if _, err := rpc.clients.DeleteClient(t.Context(), &pb.DeleteClientRequest{ClientId: id}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("DeleteClient(%d) = %v, want NotFound", id, err)
		}
		if _, err := rpc.queue.PauseDownloads(t.Context(), &pb.PauseDownloadsRequest{ClientId: id, ItemIds: []string{testHash}}); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("PauseDownloads(%d) = %v, want NotFound", id, err)
		}
	}
}

func qbittorrentSettings(name, url string, enabled bool) *pb.DownloadClient {
	return &pb.DownloadClient{
		Name: name, Enabled: enabled,
		Settings: &pb.DownloadClient_Qbittorrent{Qbittorrent: &pb.QbittorrentSettings{Url: url}},
	}
}

func createDownloadClient(t *testing.T, rpc downloadClients, client *pb.DownloadClient) *pb.DownloadClient {
	t.Helper()
	res, err := rpc.clients.CreateClient(t.Context(), &pb.CreateClientRequest{Client: client})
	if err != nil {
		t.Fatal(err)
	}
	return res.GetClient()
}

func waitForQueue(t *testing.T, rpc downloadClients, match func([]*pb.ClientQueue) bool) []*pb.ClientQueue {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		res, err := rpc.queue.GetQueue(ctx, &pb.GetQueueRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if match(res.GetQueues()) {
			return res.GetQueues()
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("queue did not reach the expected state in five seconds")
	return nil
}

// receiveQueueChange ignores only the regular speed samples, leaving every queue change visible.
func receiveQueueChange(watch armadarrv1connect.DownloadQueueServiceWatchQueueClientStream) (*pb.WatchQueueResponse, error) {
	for {
		msg, err := watch.Receive()
		if err != nil || msg.GetSpeedSampled() == nil {
			return msg, err
		}
	}
}

func downloadQueueHasOne(name string) func([]*pb.ClientQueue) bool {
	return func(queues []*pb.ClientQueue) bool {
		return len(queues) == 1 && len(queues[0].GetItems()) == 1 && queues[0].GetItems()[0].GetName() == name
	}
}

func staticTorrentClient(t *testing.T, torrentName string) (string, *atomic.Int64) {
	t.Helper()
	var requests atomic.Int64
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/v2/sync/maindata" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"name":%q,"state":"downloading"}}}`, testHash, torrentName)
	}))
	t.Cleanup(stub.Close)
	return stub.URL, &requests
}

func TestDownloadClientWritesStartMoveAndStopPolling(t *testing.T) {
	t.Parallel()
	serverA, countA := staticTorrentClient(t, "from A")
	serverB, countB := staticTorrentClient(t, "from B")
	rpc, _ := startDownloads(t, dbtest.NewUnmigrated(t), testEncryptionKey)
	client := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", serverA, true))
	waitForQueue(t, rpc, downloadQueueHasOne("from A"))
	if _, err := rpc.clients.CreateClient(t.Context(), &pb.CreateClientRequest{Client: qbittorrentSettings("Seedbox", serverB, true)}); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("create duplicate: got %v, want AlreadyExists", err)
	}

	client.GetQbittorrent().Url = serverB
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: client}); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, rpc, downloadQueueHasOne("from B"))
	aStopped := countA.Load()
	client.Enabled = false
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: client}); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, rpc, func(queues []*pb.ClientQueue) bool { return len(queues) == 0 })
	bStopped := countB.Load()
	time.Sleep(2100 * time.Millisecond)
	if countA.Load() != aStopped || countB.Load() != bStopped {
		t.Fatal("replaced or disabled session still polling")
	}
	client.Enabled = true
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: client}); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, rpc, downloadQueueHasOne("from B"))
	if _, err := rpc.clients.DeleteClient(t.Context(), &pb.DeleteClientRequest{ClientId: client.GetId()}); err != nil {
		t.Fatal(err)
	}
	waitForQueue(t, rpc, func(queues []*pb.ClientQueue) bool { return len(queues) == 0 })
	bStopped = countB.Load()
	time.Sleep(2100 * time.Millisecond)
	if countB.Load() != bStopped {
		t.Fatal("deleted session still polling")
	}
}

func TestDownloadClientPasswordIsWriteOnlyAndOmissionRetainsIt(t *testing.T) {
	t.Parallel()
	url, passwords, _ := authenticatedTorrentClient(t)
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	client := qbittorrentSettings("Seedbox", url, true)
	client.GetQbittorrent().Username = "admin"
	client.GetQbittorrent().Password = new("hunter2")
	createDownloadClient(t, rpc, client)
	wantLogin(t, passwords, "hunter2")

	listed := listOnlyClient(t, rpc).GetQbittorrent()
	if !listed.GetHasPassword() || listed.Password != nil {
		t.Fatal("ListClients should indicate a stored password without returning it")
	}
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: listOnlyClient(t, rpc)}); err != nil {
		t.Fatal(err)
	}
	wantLogin(t, passwords, "hunter2")
}

func TestSealedDownloadPasswordCanBeReplacedAfterKeyLoss(t *testing.T) {
	t.Parallel()
	url, passwords, requests := authenticatedTorrentClient(t)
	db := dbtest.New(t)
	rpc, stop := startDownloads(t, db, testEncryptionKey)
	client := qbittorrentSettings("Seedbox", url, true)
	client.GetQbittorrent().Username = "admin"
	client.GetQbittorrent().Password = new("hunter2")
	created := createDownloadClient(t, rpc, client)
	wantLogin(t, passwords, "hunter2")
	waitForQueue(t, rpc, downloadQueueHasOne("authenticated torrent"))

	pool, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var settings, sealed string
	if err := pool.QueryRow(t.Context(), `SELECT settings, secrets FROM download_clients WHERE id = $1`, created.GetId()).Scan(&settings, &sealed); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(settings, url) || strings.Contains(settings, "hunter2") || !strings.HasPrefix(sealed, "v1:") || strings.Contains(sealed, "hunter2") {
		t.Fatal("database must keep the URL readable and seal the password separately")
	}
	stop()
	before := requests.Load()
	rpc, _ = startDownloads(t, db, "different-armadarr-test-key-abcdef1234567")
	listed := listOnlyClient(t, rpc)
	settingsAfterRestart := listed.GetQbittorrent()
	if settingsAfterRestart.GetUrl() != url || !settingsAfterRestart.GetHasPassword() || settingsAfterRestart.Password != nil {
		t.Fatal("the URL and password indicator must remain readable with the wrong key")
	}
	unreachable := waitForQueue(t, rpc, func(queues []*pb.ClientQueue) bool {
		return len(queues) == 1 && queues[0].GetState().GetStatus() == pb.ConnectionStatus_CONNECTION_STATUS_UNREACHABLE
	})
	if got := unreachable[0].GetState().GetError(); got != "stored credentials cannot be decrypted, enter them again" {
		t.Fatalf("credential error = %q", got)
	}
	if requests.Load() != before {
		t.Fatal("client with undecryptable credentials contacted qBittorrent")
	}
	issueResponse, err := rpc.issues.ListIssues(t.Context(), &pb.ListIssuesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if issues := issueResponse.GetIssues(); len(issues) != 1 ||
		issues[0].GetSource() != "downloads.poller" || issues[0].GetReason() != "client_misconfigured" ||
		issues[0].GetScope() != strconv.Itoa(int(created.GetId())) || issues[0].GetSubject() != strconv.Itoa(int(created.GetId())) ||
		issues[0].GetParams()["name"] != "Seedbox" || issues[0].GetParams()["error"] != "stored credentials cannot be decrypted, enter them again" {
		t.Fatalf("unexpected credential issue: %v", issues)
	}
	settingsAfterRestart.Password = new("replacement")
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: listed}); err != nil {
		t.Fatal(err)
	}
	issueResponse, err = rpc.issues.ListIssues(t.Context(), &pb.ListIssuesRequest{IncludeDismissed: true})
	if err != nil {
		t.Fatal(err)
	}
	if issues := issueResponse.GetIssues(); len(issues) != 0 {
		t.Fatalf("issue was not cleared when the replacement session opened: %v", issues)
	}
	wantLogin(t, passwords, "replacement")
	waitForQueue(t, rpc, downloadQueueHasOne("authenticated torrent"))
}

func authenticatedTorrentClient(t *testing.T) (string, <-chan string, *atomic.Int64) {
	t.Helper()
	passwords := make(chan string, 8)
	var requests atomic.Int64
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/api/v2/auth/login":
			select {
			case passwords <- r.FormValue("password"):
			default:
				t.Error("unexpected number of login requests")
			}
			http.SetCookie(w, &http.Cookie{Name: "QBT_SID_9999", Value: "test", Path: "/"}) //nolint:gosec // the fixture runs over plain HTTP
		case "/api/v2/sync/maindata":
			if _, err := r.Cookie("QBT_SID_9999"); err != nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"name":"authenticated torrent","state":"downloading"}}}`, testHash)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stub.Close)
	return stub.URL, passwords, &requests
}

func listOnlyClient(t *testing.T, rpc downloadClients) *pb.DownloadClient {
	t.Helper()
	listed, err := rpc.clients.ListClients(t.Context(), &pb.ListClientsRequest{})
	if err != nil || len(listed.GetClients()) != 1 {
		t.Fatalf("ListClients should return one client: %v", err)
	}
	return listed.GetClients()[0]
}

func wantLogin(t *testing.T, passwords <-chan string, want string) {
	t.Helper()
	select {
	case got := <-passwords:
		if got != want {
			t.Fatal("qBittorrent received the wrong login password")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("qBittorrent did not receive a login request")
	}
}

func TestWatchQueueStartsWithSnapshotAndOnlySendsChangedItems(t *testing.T) {
	t.Parallel()
	var changed, unchanged atomic.Bool
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid, _ := strconv.Atoi(r.URL.Query().Get("rid"))
		switch {
		case rid == 0:
			fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"progress":0.1},"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb":{"progress":0.3}}}`, testHash)
		case rid == 1 && changed.Load():
			fmt.Fprintf(w, `{"rid":2,"torrents":{"%s":{"progress":0.2}}}`, testHash)
		default:
			if rid == 2 {
				unchanged.Store(true)
			}
			fmt.Fprintf(w, `{"rid":%d}`, rid)
		}
	}))
	t.Cleanup(stub.Close)
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", stub.URL, true))
	waitForQueue(t, rpc, func(queues []*pb.ClientQueue) bool {
		return len(queues) == 1 && len(queues[0].GetItems()) == 2
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	watch, err := rpc.queue.WatchQueue(ctx, &pb.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	first, err := watch.Receive()
	if err != nil || len(first.GetSnapshot().GetQueues()) != 1 || len(first.GetSnapshot().GetQueues()[0].GetItems()) != 2 {
		t.Fatalf("first event should be the two-item snapshot: %v, %v", first, err)
	}
	changed.Store(true)
	next, err := receiveQueueChange(watch)
	items := next.GetItemsChanged().GetUpserted()
	if err != nil || len(items) != 1 || items[0].GetId() != testHash || items[0].GetProgress() != 0.2 || len(next.GetItemsChanged().GetRemoved()) != 0 {
		t.Fatalf("next event should only change the first torrent's progress: %v, %v", next, err)
	}
	unexpected := make(chan string, 1)
	go func() {
		msg, err := receiveQueueChange(watch)
		unexpected <- fmt.Sprintf("stream sent %v or closed early: %v", msg, err)
	}()
	select {
	case problem := <-unexpected:
		t.Fatal(problem)
	case <-time.After(2500 * time.Millisecond):
		cancel()
		<-unexpected
		if !unchanged.Load() {
			t.Fatal("stub did not receive the next unchanged poll")
		}
	}
}

func TestDownloadActionsRejectUnsafeInputsWithoutCallingQbittorrent(t *testing.T) {
	t.Parallel()
	var actionCalls atomic.Int64
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/sync/maindata" {
			fmt.Fprint(w, `{"rid":1,"full_update":true}`)
			return
		}
		actionCalls.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(stub.Close)
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	client := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", stub.URL, true)).GetId()
	for _, ids := range [][]string{nil, {"all"}, {testHash + "|" + testHash}, {strings.ToUpper(testHash)}} {
		if _, err := rpc.queue.PauseDownloads(t.Context(), &pb.PauseDownloadsRequest{ClientId: client, ItemIds: ids}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("PauseDownloads(%q) = %v, want InvalidArgument", ids, err)
		}
	}
	magnet := "magnet:?xt=urn:btih:" + testHash
	for _, source := range []string{"https://example.org/x.torrent", magnet + "\n" + magnet, "magnet:?dn=missing-xt"} {
		_, err := rpc.queue.AddDownload(t.Context(), &pb.AddDownloadRequest{ClientId: client, Source: &pb.AddDownloadRequest_MagnetUri{MagnetUri: source}})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("AddDownload(%q) = %v, want InvalidArgument", source, err)
		}
	}
	_, err := rpc.queue.AddDownload(t.Context(), &pb.AddDownloadRequest{ClientId: client, Source: &pb.AddDownloadRequest_TorrentFile{TorrentFile: make([]byte, (8<<20)+1)}})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("AddDownload(oversized file) = %v, want InvalidArgument", err)
	}
	if got := actionCalls.Load(); got != 0 {
		t.Errorf("qBittorrent received %d unexpected action requests", got)
	}
}

func TestAddDownloadReportsVendorRefusalAsInvalidArgument(t *testing.T) {
	t.Parallel()
	var mode atomic.Int32
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/sync/maindata":
			fmt.Fprint(w, `{"rid":1,"full_update":true}`)
		case "/api/v2/torrents/add":
			switch mode.Load() {
			case 1:
				w.WriteHeader(http.StatusUnsupportedMediaType)
			case 2:
				w.WriteHeader(http.StatusConflict)
			case 3:
				fmt.Fprint(w, "Fails.")
			case 4:
				fmt.Fprint(w, "Ok.")
			case 5:
				w.WriteHeader(http.StatusAccepted)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stub.Close)
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	client := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", stub.URL, true)).GetId()
	for _, tc := range []struct {
		name string
		mode int32
		want connect.Code
	}{
		{"unsupported media type", 1, connect.CodeInvalidArgument},
		{"conflict", 2, connect.CodeInvalidArgument},
		{"old refusal body", 3, connect.CodeInvalidArgument},
		{"ok body", 4, 0},
		{"accepted", 5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode.Store(tc.mode)
			_, err := rpc.queue.AddDownload(t.Context(), &pb.AddDownloadRequest{ClientId: client, Source: &pb.AddDownloadRequest_MagnetUri{MagnetUri: "magnet:?xt=urn:btih:" + testHash}})
			if (tc.want == 0 && err != nil) || (tc.want != 0 && connect.CodeOf(err) != tc.want) {
				t.Fatalf("AddDownload() = %v, want success or code %v", err, tc.want)
			}
		})
	}
}

func TestPauseDownloadClientErrorsAndPollEffect(t *testing.T) {
	t.Parallel()
	var paused atomic.Bool
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/sync/maindata":
			state := "downloading"
			if paused.Load() {
				state = "stoppedDL"
			}
			fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"name":"active torrent","state":%q}}}`, testHash, state)
		case "/api/v2/app/webapiVersion":
			fmt.Fprint(w, "2.11.0")
		case "/api/v2/torrents/stop":
			if r.FormValue("hashes") != testHash {
				t.Error("pause requested the wrong torrent")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			paused.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stub.Close)
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	enabled := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", stub.URL, true)).GetId()
	disabled := createDownloadClient(t, rpc, qbittorrentSettings("Off", stub.URL, false)).GetId()
	unavailable := createDownloadClient(t, rpc, qbittorrentSettings("Down", down.URL, true)).GetId()
	pause := func(id int32) error {
		_, err := rpc.queue.PauseDownloads(t.Context(), &pb.PauseDownloadsRequest{ClientId: id, ItemIds: []string{testHash}})
		return err
	}
	for _, tc := range []struct {
		id   int32
		want connect.Code
	}{
		{disabled, connect.CodeUnavailable},
		{unavailable, connect.CodeUnavailable},
	} {
		if err := pause(tc.id); connect.CodeOf(err) != tc.want {
			t.Errorf("PauseDownloads(%d) = %v, want %v", tc.id, err, tc.want)
		}
	}
	waitForQueue(t, rpc, func(queues []*pb.ClientQueue) bool {
		return len(queues) == 2 && len(queues[0].GetItems())+len(queues[1].GetItems()) == 1 &&
			queues[0].GetState().GetStatus() != pb.ConnectionStatus_CONNECTION_STATUS_CONNECTING &&
			queues[1].GetState().GetStatus() != pb.ConnectionStatus_CONNECTION_STATUS_CONNECTING
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	watch, err := rpc.queue.WatchQueue(ctx, &pb.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	if first, err := watch.Receive(); err != nil || first.GetSnapshot() == nil {
		t.Fatalf("expected initial snapshot: %v, %v", first, err)
	}
	if err := pause(enabled); err != nil {
		t.Fatal(err)
	}
	next, err := receiveQueueChange(watch)
	change := next.GetItemsChanged()
	if err != nil || change.GetClientId() != enabled || len(change.GetUpserted()) != 1 || change.GetUpserted()[0].GetId() != testHash || change.GetUpserted()[0].GetStatus() != pb.DownloadStatus_DOWNLOAD_STATUS_PAUSED {
		t.Fatalf("expected the poll to publish the paused torrent: %v, %v", next, err)
	}
}

func TestAddDownloadAcceptsEightMiBOverConnectJSON(t *testing.T) {
	t.Parallel()
	var bytesReceived atomic.Int64
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/sync/maindata":
			fmt.Fprint(w, `{"rid":1,"full_update":true}`)
		case "/api/v2/torrents/add":
			reader, err := r.MultipartReader()
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			part, err := reader.NextPart()
			if err != nil || part.FormName() != "torrents" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			size, err := io.Copy(io.Discard, part)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			bytesReceived.Store(size)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(stub.Close)
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey, connecthttp.WithProtoJSON())
	client := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", stub.URL, true)).GetId()
	const limit = 8 << 20
	_, err := rpc.queue.AddDownload(t.Context(), &pb.AddDownloadRequest{ClientId: client, Source: &pb.AddDownloadRequest_TorrentFile{TorrentFile: make([]byte, limit)}})
	if err != nil || bytesReceived.Load() != limit {
		t.Fatalf("AddDownload at the file limit = %v; stub received %d bytes, want %d", err, bytesReceived.Load(), limit)
	}
}

func TestDeleteCannotUseAReplacementSession(t *testing.T) {
	t.Parallel()
	type deletion struct {
		hashes, deleteFiles string
	}
	stub := func(name string) (string, <-chan deletion) {
		calls := make(chan deletion, 3)
		var deleted atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v2/sync/maindata":
				if deleted.Load() {
					fmt.Fprint(w, `{"rid":1,"full_update":true,"torrents":{}}`)
					return
				}
				fmt.Fprintf(w, `{"rid":1,"full_update":true,"torrents":{"%s":{"name":%q,"state":"stoppedDL"}}}`, testHash, name)
			case "/api/v2/torrents/info":
				if r.URL.Query().Get("hashes") == testHash && !deleted.Load() {
					fmt.Fprintf(w, `[{"hash":%q}]`, testHash)
				} else {
					fmt.Fprint(w, `[]`)
				}
			case "/api/v2/torrents/delete":
				deleted.Store(true)
				select {
				case calls <- deletion{r.FormValue("hashes"), r.FormValue("deleteFiles")}:
				default:
					t.Error("more deletes than RPCs")
				}
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)
		return server.URL, calls
	}
	oldURL, oldCalls := stub("old torrent")
	newURL, newCalls := stub("replacement torrent")
	rpc, _ := startDownloads(t, dbtest.New(t), testEncryptionKey)
	client := createDownloadClient(t, rpc, qbittorrentSettings("Seedbox", oldURL, true))
	oldSession := waitForQueue(t, rpc, downloadQueueHasOne("old torrent"))[0].GetState().GetSessionId()
	client.GetQbittorrent().Url = newURL
	if _, err := rpc.clients.UpdateClient(t.Context(), &pb.UpdateClientRequest{Client: client}); err != nil {
		t.Fatal(err)
	}
	newSession := waitForQueue(t, rpc, downloadQueueHasOne("replacement torrent"))[0].GetState().GetSessionId()
	if oldSession == "" || newSession == "" || oldSession == newSession {
		t.Fatalf("expected different session IDs, got %q and %q", oldSession, newSession)
	}
	request := &pb.DeleteDownloadsRequest{ClientId: client.GetId(), ItemIds: []string{testHash}, DeleteFiles: true}
	if _, err := rpc.queue.DeleteDownloads(t.Context(), request); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing session: got %v, want InvalidArgument", err)
	}
	request.SessionId = oldSession
	if _, err := rpc.queue.DeleteDownloads(t.Context(), request); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("replaced session: got %v, want FailedPrecondition", err)
	}
	select {
	case call := <-oldCalls:
		t.Fatalf("old host unexpectedly received a delete: %+v", call)
	case call := <-newCalls:
		t.Fatalf("replacement host unexpectedly received a stale delete: %+v", call)
	default:
	}
	request.SessionId = newSession
	request.DeleteFiles = false // Legacy protobuf callers omit the field when it is false.
	if _, err := rpc.queue.DeleteDownloads(t.Context(), request); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("missing file deletion acknowledgement: got %v, want InvalidArgument", err)
	}
	select {
	case call := <-newCalls:
		t.Fatalf("replacement host unexpectedly received an unacknowledged delete: %+v", call)
	default:
	}

	request.DeleteFiles = true
	if _, err := rpc.queue.DeleteDownloads(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	select {
	case call := <-oldCalls:
		t.Fatalf("old host unexpectedly received a delete: %+v", call)
	case call := <-newCalls:
		if call != (deletion{hashes: testHash, deleteFiles: "true"}) {
			t.Fatalf("delete targeted the wrong torrent or omitted deleteFiles: %+v", call)
		}
	default:
		t.Fatal("replacement host did not receive the valid delete")
	}
}
