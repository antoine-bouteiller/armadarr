package system_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/system"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	systemservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/system"
)

func TestWatchSystemStatusSamplesOnlyOnDemand(t *testing.T) {
	root := procFixture(t)
	writeProcStat(t, root, "cpu 20 0 0 80 0 0 0 0\ncpu0 20 0 0 80\n")
	synctest.Test(t, func(t *testing.T) {
		var probes atomic.Int32
		server := watchServer(root, func(path string) (system.Usage, error) {
			if path == "/" {
				probes.Add(1)
			}
			return diskUsage, nil
		})
		advance(4 * time.Second)
		if got := probes.Load(); got != 0 {
			t.Fatalf("root probes with no subscriber = %d; want 0", got)
		}

		opened := time.Now()
		watch := openWatch(t.Context(), server)
		defer watch.cancel()
		synctest.Wait()
		writeProcStat(t, root, "cpu 45 0 0 155 0 0 0 0\ncpu0 45 0 0 155\n")
		advance(1999 * time.Millisecond)
		watch.expectNoStatus(t)
		if got := probes.Load(); got != 0 {
			t.Fatalf("root probes before the first tick = %d; want 0", got)
		}
		advance(time.Millisecond)
		first := watch.expectStatus(t, opened.Add(2*time.Second))
		if first.CpuUsage == nil || first.GetCpuUsage() != 0.25 || first.GetCpuCores() != 1 ||
			first.GetMemoryTotalBytes() != 16384 || first.GetMemoryUsedBytes() != 6144 {
			t.Errorf("first status = %v; want 25%% CPU, 1 core and 6/16 KiB memory", first)
		}
		writeProcStat(t, root, "cpu 95 0 0 205 0 0 0 0\ncpu0 95 0 0 205\n")
		advance(2 * time.Second)
		second := watch.expectStatus(t, opened.Add(4*time.Second))
		if got := probes.Load(); second.CpuUsage == nil || second.GetCpuUsage() != 0.5 || got != 2 {
			t.Errorf("second status = %v, root probes = %d; want 50%% CPU and 2 probes total", second, got)
		}

		watch.cancel()
		synctest.Wait()
		select {
		case err := <-watch.done:
			if err != nil {
				t.Fatalf("stream cancellation: %v", err)
			}
		default:
			t.Fatal("watch still running after cancellation")
		}
		advance(4 * time.Second)
		watch.expectNoStatus(t)
		if got := probes.Load(); got != 2 {
			t.Errorf("root probes after cancellation = %d; want 2 total", got)
		}
	})
}

var diskUsage = system.Usage{Blocks: 100, FreeBlocks: 40, AvailableBlocks: 25, FragmentSize: 1024}

func procFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "self"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"self/mountinfo": "30 25 259:1 / / rw - ext4 /dev/root rw\n35 30 0:52 / /mnt/media rw - nfs4 server:/share rw\n",
		"meminfo":        "MemTotal: 16 kB\nMemAvailable: 10 kB\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func writeProcStat(t *testing.T, root, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "stat"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func watchServer(root string, probe func(string) (system.Usage, error)) *connect.Server {
	server := connect.NewServer()
	systemservice.New(system.New(root, probe)).Register(server)
	return server
}

type delivered struct {
	at       time.Time
	response *pb.WatchSystemStatusResponse
}

// In-memory transport for the registered Connect method. Socket reads would
// not participate in synctest's fake clock.
type watchStream struct {
	messages chan delivered
	done     chan error
	cancel   context.CancelFunc
}

func (s watchStream) Receive(any) error  { return nil } // Empty request.
func (s watchStream) SendHeaders() error { return nil }
func (s watchStream) Send(msg any) error {
	s.messages <- delivered{time.Now(), proto.CloneOf(msg.(*pb.WatchSystemStatusResponse))}
	return nil
}

func openWatch(ctx context.Context, server *connect.Server) watchStream {
	ctx, cancel := context.WithCancel(ctx)
	stream := watchStream{messages: make(chan delivered, 8), done: make(chan error, 1), cancel: cancel}
	go func() {
		stream.done <- server.Call(ctx, armadarrv1connect.SystemServiceWatchSystemStatusProcedure, nil, stream)
	}()
	return stream
}

func advance(d time.Duration) { time.Sleep(d); synctest.Wait() }

func (s watchStream) expectNoStatus(t *testing.T) {
	t.Helper()
	select {
	case got := <-s.messages:
		t.Fatalf("unexpected response: %v", got.response)
	case err := <-s.done:
		t.Fatalf("stream ended before the next status: %v", err)
	default:
	}
}

func (s watchStream) expectStatus(t *testing.T, expected time.Time) *pb.SystemStatus {
	t.Helper()
	select {
	case got := <-s.messages:
		if !got.at.Equal(expected) {
			t.Errorf("response sent at %s; want %s", got.at, expected)
		}
		if got.response.GetStatus() == nil {
			t.Fatal("response did not contain a status")
		}
		return got.response.GetStatus()
	case err := <-s.done:
		t.Fatalf("stream ended before a status: %v", err)
	default:
		t.Fatalf("no status at %s", expected)
	}
	return nil
}

func TestWatchSystemStatusSharesBlockedProbeAcrossStreams(t *testing.T) {
	root := procFixture(t)
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		var mediaCalls atomic.Int32
		probe := func(path string) (system.Usage, error) {
			if path == "/mnt/media" && mediaCalls.Add(1) == 1 {
				<-release
			}
			return diskUsage, nil
		}
		// Even separate monitors in the process must join the same in-flight probe.
		firstServer, secondServer := watchServer(root, probe), watchServer(root, probe)
		opened := time.Now()
		first := openWatch(t.Context(), firstServer)
		defer first.cancel()
		advance(2999 * time.Millisecond)
		first.expectNoStatus(t)
		advance(time.Millisecond)
		expectDisks(t, first.expectStatus(t, opened.Add(3*time.Second)), false)

		second := openWatch(t.Context(), secondServer)
		defer second.cancel()
		advance(2 * time.Second)
		expectDisks(t, first.expectStatus(t, opened.Add(5*time.Second)), false)
		second.expectNoStatus(t)
		advance(time.Second)
		expectDisks(t, second.expectStatus(t, opened.Add(6*time.Second)), false)
		if got := mediaCalls.Load(); got != 1 {
			t.Fatalf("media calls while the first is blocked = %d; want 1", got)
		}

		unblock()
		synctest.Wait()
		expectDisks(t, first.expectStatus(t, opened.Add(6*time.Second)), true)
		advance(time.Second)
		expectDisks(t, second.expectStatus(t, opened.Add(7*time.Second)), true)
		if got := mediaCalls.Load(); got != 2 {
			t.Fatalf("media calls after recovery = %d; want 2", got)
		}
	})
}

func expectDisks(t *testing.T, status *pb.SystemStatus, mediaAvailable bool) {
	t.Helper()
	wantRoot := &pb.Filesystem{
		MountPoint: "/", FsType: "ext4", SizeBytes: 102400, UsedBytes: 61440, AvailableBytes: 25600,
	}
	wantMedia := &pb.Filesystem{MountPoint: "/mnt/media", FsType: "nfs4", Unavailable: !mediaAvailable}
	if mediaAvailable {
		wantMedia.SizeBytes, wantMedia.UsedBytes, wantMedia.AvailableBytes = 102400, 61440, 25600
	}
	got := status.GetFilesystems()
	if len(got) != 2 || !proto.Equal(got[0], wantRoot) || !proto.Equal(got[1], wantMedia) {
		t.Errorf("filesystems = %v; want %v and %v", got, wantRoot, wantMedia)
	}
}

func TestWatchSystemStatusSharesSlowProbeResult(t *testing.T) {
	root := procFixture(t)
	synctest.Test(t, func(t *testing.T) {
		var mediaCalls atomic.Int32
		server := watchServer(root, func(path string) (system.Usage, error) {
			if path == "/mnt/media" {
				mediaCalls.Add(1)
				time.Sleep(300 * time.Millisecond)
			}
			return diskUsage, nil
		})
		opened := time.Now()
		first, second := openWatch(t.Context(), server), openWatch(t.Context(), server)
		defer func() {
			first.cancel()
			second.cancel()
			// Let an outstanding probe return even if an assertion stops the test early.
			advance(300 * time.Millisecond)
		}()
		advance(2299 * time.Millisecond)
		first.expectNoStatus(t)
		second.expectNoStatus(t)
		advance(time.Millisecond)
		for _, stream := range []watchStream{first, second} {
			status := stream.expectStatus(t, opened.Add(2300*time.Millisecond))
			expectDisks(t, status, true)
			if status.CpuUsage != nil {
				t.Errorf("CPU usage = %v, want unset without proc stat", status.GetCpuUsage())
			}
		}
		if got := mediaCalls.Load(); got != 1 {
			t.Errorf("media calls on a shared tick = %d; want 1", got)
		}
	})
}
