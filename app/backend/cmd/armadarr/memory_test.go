package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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
	var runs []memResult
	for i := range memoryRuns {
		r := runMemoryChild(t)
		t.Logf("run %d: %s", i+1, r)
		runs = append(runs, r)
	}
	m := medianResult(runs)
	t.Logf("median: %s", m)
	if m.GoHeld > idleBudget {
		t.Errorf("idle Go memory %s exceeds %s", mib(m.GoHeld), mib(idleBudget))
	}
	if m.PeakRSS > peakBudget {
		t.Errorf("peak RSS %s exceeds %s", mib(m.PeakRSS), mib(peakBudget))
	}
}

func runMemoryChild(t *testing.T) memResult {
	t.Helper()
	//nolint:gosec // re-runs this test binary
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMemoryChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), envMemoryChild+"=1")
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
	vars := databaseEnv(dbtest.New(t))
	vars["ARMADARR_DEV_LISTEN"] = address
	vars["ARMADARR_PUBLIC_LISTEN"] = ""
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(key string) string {
			if v, ok := vars[key]; ok {
				return v
			}
			return os.Getenv(key)
		})
	}()

	base := "http://" + address
	health := armadarrv1connect.NewHealthServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, base+"/api")))
	waitHealthy(t, health, done)
	for range 200 {
		if _, err := health.Check(ctx, &armadarrv1.CheckRequest{}); err != nil {
			t.Fatal(err)
		}
		getPage(t, base+"/")
	}
	time.Sleep(memoryIdle)
	// The first GC moves sync.Pool contents to the victim cache, and FreeOSMemory's GC drops them. It then
	// returns the free heap at once, which Go otherwise releases gradually.
	runtime.GC()
	debug.FreeOSMemory()
	r := measure()

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r)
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
	s := []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/sched/goroutines:goroutines"},
	}
	metrics.Read(s)
	return memResult{
		HeapLive:   s[0].Value.Uint64(),
		GoHeld:     s[1].Value.Uint64() - s[2].Value.Uint64(),
		PeakRSS:    peakRSS(),
		Goroutines: s[3].Value.Uint64(),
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
