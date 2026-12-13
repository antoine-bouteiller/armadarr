package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const (
	envMemory      = "ARMADARR_MEMORY"
	envMemoryChild = "ARMADARR_MEMORY_CHILD"
	memoryRuns     = 3
	memoryIdle     = 10 * time.Second

	idleBudget = 32 << 20
	peakBudget = 64 << 20
)

type memResult struct {
	HeapLive   uint64 `json:"heap_live"`
	GoHeld     uint64 `json:"go_held"`
	PeakRSS    uint64 `json:"peak_rss"`
	Goroutines uint64 `json:"goroutines"`
}

// TestMemoryBudget runs the server in fresh processes, because peak RSS covers a process's whole life.
func TestMemoryBudget(t *testing.T) {
	if os.Getenv(envMemory) == "" {
		t.Skip("set " + envMemory + "=1 to measure the server's memory")
	}
	guide := memoryGuideServer(t)
	var runs []memResult
	for i := range memoryRuns {
		r := runMemoryChild(t, guide.URL)
		t.Logf("run %d: %s", i+1, r)
		runs = append(runs, r)
	}
	median := medianResult(runs)
	t.Logf("median: %s", median)
	if median.GoHeld > idleBudget {
		t.Errorf("idle Go memory %s exceeds %s", mib(median.GoHeld), mib(idleBudget))
	}
	if median.PeakRSS > peakBudget {
		t.Errorf("peak RSS %s exceeds %s", mib(median.PeakRSS), mib(peakBudget))
	}
}

func runMemoryChild(t *testing.T, guideURL string) memResult {
	t.Helper()
	//nolint:gosec // re-runs this test binary
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMemoryChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), envMemoryChild+"=1", envMemoryGuideURL+"="+guideURL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if _, raw, ok := strings.Cut(sc.Text(), "MEMRESULT "); ok {
			var r memResult
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				t.Fatal(err)
			}
			return r
		}
	}
	t.Fatalf("child printed no result:\n%s", out)
	return memResult{}
}

// TestMemoryChild is one measured run, started by TestMemoryBudget.
func TestMemoryChild(t *testing.T) {
	if os.Getenv(envMemoryChild) == "" {
		t.Skip("started by TestMemoryBudget")
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	db := dbtest.New(t)
	root, tmdbURL := memoryLibrary(t)
	vars := databaseEnv(db)
	vars["ARMADARR_DEV_LISTEN"] = address
	vars["ARMADARR_PUBLIC_LISTEN"] = ""
	vars["TMDB_API_URL"] = tmdbURL
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- runWithGuide(ctx, func(key string) string {
			if v, ok := vars[key]; ok {
				return v
			}
			return os.Getenv(key)
		}, func(ctx context.Context) (*trash.Guide, error) {
			return trash.Download(ctx, http.DefaultClient, os.Getenv(envMemoryGuideURL))
		})
	}()

	base := "http://" + address
	client := connect.NewClient(connecthttp.NewTransport(http.DefaultClient, base+"/api"))
	health := armadarrv1connect.NewHealthServiceClient(client)
	waitHealthy(t, health, done)
	syncMemoryGuide(t, client, done)
	scanMemoryLibrary(t, done, client, db, root)
	rpc := downloadClients{
		clients: armadarrv1connect.NewDownloadClientServiceClient(client),
		queue:   armadarrv1connect.NewDownloadQueueServiceClient(client),
	}
	stub := memoryDownloadClient(t)
	createDownloadClient(t, rpc, qbittorrentSettings("Memory client", stub.URL, true))
	waitForQueue(t, rpc, func(queues []*armadarrv1.ClientQueue) bool {
		return len(queues) == 1 && len(queues[0].GetItems()) == memoryTorrents
	})
	watchCtx, cancelWatch := context.WithTimeout(ctx, memoryIdle+10*time.Second)
	defer cancelWatch()
	watch, err := rpc.queue.WatchQueue(watchCtx, &armadarrv1.WatchQueueRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	if first, err := watch.Receive(); err != nil || first.GetSnapshot() == nil {
		t.Fatalf("watch first message = %v, %v; want queue snapshot", first, err)
	}
	for range 200 {
		if _, err := health.Check(ctx, &armadarrv1.CheckRequest{}); err != nil {
			t.Fatal(err)
		}
		getPage(t, base+"/")
	}
	time.Sleep(memoryIdle)
	if next, err := receiveQueueChange(watch); err != nil || len(next.GetItemsChanged().GetUpserted()) != memoryChanges {
		t.Fatalf("watch after idle = %v, %v; want %d changed torrents", next, err, memoryChanges)
	}
	// The first GC moves sync.Pool contents to the victim cache, and FreeOSMemory's GC drops them. It then
	// returns the free heap at once, which Go otherwise releases gradually.
	runtime.GC()
	debug.FreeOSMemory()
	result := measure()

	cancelWatch()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("MEMRESULT " + string(raw))
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func waitHealthy(t *testing.T, health armadarrv1connect.HealthServiceClient, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("server stopped: %v", err)
		default:
		}
		_, err := health.Check(t.Context(), &armadarrv1.CheckRequest{})
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server not healthy: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func getPage(t *testing.T, url string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

func measure() memResult {
	samples := []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/sched/goroutines:goroutines"},
	}
	metrics.Read(samples)
	return memResult{
		HeapLive:   samples[0].Value.Uint64(),
		GoHeld:     samples[1].Value.Uint64() - samples[2].Value.Uint64(),
		PeakRSS:    peakRSS(),
		Goroutines: samples[3].Value.Uint64(),
	}
}

func peakRSS() uint64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	// Darwin reports bytes, Linux kibibytes.
	peak := uint64(max(ru.Maxrss, 0)) //nolint:gosec // clamped to zero
	if runtime.GOOS == "darwin" {
		return peak
	}
	return peak << 10
}

func medianResult(rs []memResult) memResult {
	pick := func(f func(memResult) uint64) uint64 {
		v := make([]uint64, len(rs))
		for i, r := range rs {
			v[i] = f(r)
		}
		slices.Sort(v)
		return v[len(v)/2]
	}
	return memResult{
		HeapLive:   pick(func(r memResult) uint64 { return r.HeapLive }),
		GoHeld:     pick(func(r memResult) uint64 { return r.GoHeld }),
		PeakRSS:    pick(func(r memResult) uint64 { return r.PeakRSS }),
		Goroutines: pick(func(r memResult) uint64 { return r.Goroutines }),
	}
}

func (r memResult) String() string {
	return fmt.Sprintf("heap live %s, Go held %s, peak RSS %s, %d goroutines", mib(r.HeapLive), mib(r.GoHeld), mib(r.PeakRSS), r.Goroutines)
}

func mib(b uint64) string { return fmt.Sprintf("%.1f MiB", float64(b)/(1<<20)) }

const (
	memoryTorrents = 2000
	memoryChanges  = 50
)

func memoryDownloadClient(t *testing.T) *httptest.Server {
	t.Helper()
	magnet := "magnet:?xt=urn:btih:" + strings.Repeat("b", 40) + "&dn="
	row := fmt.Sprintf(`{"added_on":1730727600,"amount_left":800000,"auto_tmm":false,
"availability":1.5,"category":"tv","comment":"","completed":200000,"completion_on":-1,
"content_path":%q,"dl_limit":0,"dlspeed":400,"download_path":"","downloaded":200000,
"downloaded_session":200000,"eta":2000,"f_l_piece_prio":false,"force_start":false,
"has_metadata":true,"inactive_seeding_time_limit":-2,"infohash_v1":"1234567890123456789012345678901234567890",
"infohash_v2":"","last_activity":1730727601,"magnet_uri":%q,"max_inactive_seeding_time":-1,
"max_ratio":-1,"max_seeding_time":-1,"name":%q,"num_complete":4,"num_incomplete":5,
"num_leechs":1,"num_seeds":2,"popularity":0.4,"priority":1,"private":false,"progress":0.2,
"ratio":0.5,"ratio_limit":-2,"reannounce":1800,"root_path":"","save_path":"/downloads",
"seeding_time":0,"seeding_time_limit":-2,"seen_complete":1730727599,"seq_dl":false,
"size":1000000,"state":"downloading","super_seeding":false,"tags":"","time_active":1,
"total_size":1000000,"tracker":"udp://tracker.example.test:6969","trackers_count":1,
"uploaded":100000,"uploaded_session":100000,"up_limit":0,"upspeed":100}`,
		"/"+strings.Repeat("x", 79), magnet+strings.Repeat("m", 300-len(magnet)), strings.Repeat("n", 80))
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/sync/maindata" {
			http.NotFound(w, r)
			return
		}
		rid, err := strconv.Atoi(r.URL.Query().Get("rid"))
		if err != nil || rid < 0 {
			http.Error(w, "invalid rid", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"rid":%d,"full_update":%t,"torrents":{`, rid+1, rid == 0)
		count, torrent := memoryTorrents, row
		if rid != 0 {
			count = memoryChanges
			if rid%2 == 0 {
				torrent = `{"progress":0.3}`
			} else {
				torrent = `{"progress":0.4}`
			}
		}
		for i := range count {
			if i != 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `"%040x":%s`, i+1, torrent)
		}
		fmt.Fprint(w, "}}")
	}))
	t.Cleanup(stub.Close)
	return stub
}
