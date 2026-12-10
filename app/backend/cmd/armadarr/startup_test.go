package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const fixtureLock = 7342

type started struct {
	listeners []string
	health    armadarrv1connect.HealthServiceClient
	done      chan error
	cancel    context.CancelFunc
	exited    bool
}

// start runs the server on db with the development and public listeners.
func start(t *testing.T, db config.Postgres) *started {
	t.Helper()
	return startWithGuide(t, db, unavailableGuide)
}

func unavailableGuide(context.Context) (*trash.Guide, error) {
	return nil, errors.New("no TRaSH guide in this test")
}

// emptyTestGuide holds no profiles, formats or sizes, only the default naming templates.
func emptyTestGuide(context.Context) (*trash.Guide, error) {
	return &trash.Guide{
		Commit: "empty",
		Movie:  trash.Kind{Naming: map[string]map[string]string{"movie": {"standard": "{Movie CleanTitle}"}}},
		Series: trash.Kind{Naming: map[string]map[string]string{
			"season":            {"default": "Season {season:00}"},
			"episodes.standard": {"default": "{Episode CleanTitle}"},
			"episodes.daily":    {"default": "{Air-Date}"},
			"episodes.anime":    {"default": "{absolute:000}"},
		}},
	}, nil
}

func startWithGuide(t *testing.T, db config.Postgres, download func(context.Context) (*trash.Guide, error)) *started {
	t.Helper()
	return startWithEnv(t, db, download, nil)
}

func startWithEnv(t *testing.T, db config.Postgres, download func(context.Context) (*trash.Guide, error), extra map[string]string) *started {
	t.Helper()
	dev := net.JoinHostPort("127.0.0.1", fmt.Sprint(freePort(t)))
	public := net.JoinHostPort("127.0.0.1", fmt.Sprint(freePort(t)))
	vars := databaseEnv(db)
	vars["ARMADARR_DEV_LISTEN"] = dev
	vars["ARMADARR_PUBLIC_LISTEN"] = public
	vars["ARMADARR_ACCESS_TEAM_DOMAIN"] = "https://example.cloudflareaccess.com"
	vars["ARMADARR_ACCESS_AUD"] = "armadarr"
	vars["GOMEMLIMIT"] = "off"
	maps.Copy(vars, extra)

	ctx, cancel := context.WithCancel(t.Context())
	app := &started{
		listeners: []string{dev, public},
		health:    armadarrv1connect.NewHealthServiceClient(connect.NewClient(connecthttp.NewTransport(http.DefaultClient, "http://"+dev+"/api"))),
		done:      make(chan error, 1),
		cancel:    cancel,
	}
	go func() { app.done <- runWithGuide(ctx, func(key string) string { return vars[key] }, download) }()
	t.Cleanup(func() { app.stop(t) })
	return app
}

func (s *started) stop(t *testing.T) {
	t.Helper()
	s.cancel()
	if s.exited {
		return
	}
	s.exited = true
	select {
	case err := <-s.done:
		if err != nil {
			t.Errorf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("server did not stop")
	}
}

func (s *started) assertNotServing(t *testing.T) {
	t.Helper()
	for _, address := range s.listeners {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", address)
		if err == nil {
			_ = conn.Close()
			t.Fatalf("%s accepted a connection before startup finished", address)
		}
	}
}

func (s *started) exitError(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		s.exited = true
		if err == nil {
			t.Fatal("run returned nil, want an error")
		}
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("server did not exit")
		return nil
	}
}

func useMigrations(t *testing.T, fsys fs.FS) {
	t.Helper()
	orig := migrate
	t.Cleanup(func() { migrate = orig })
	migrate = appendMigrations(orig, database.MigrateFS, fsys)
}

func appendMigrations[P any](base func(context.Context, P) error, extra func(context.Context, P, fs.FS) error, fsys fs.FS) func(context.Context, P) error {
	return func(ctx context.Context, pool P) error {
		if err := base(ctx, pool); err != nil {
			return err
		}
		return extra(ctx, pool, fsys)
	}
}

func TestServesHealthOnFreshDatabase(t *testing.T) {
	s := start(t, dbtest.NewUnmigrated(t))

	waitHealthy(t, s.health, s.done)
}

func TestExitsWhenDatabaseSocketIsMissing(t *testing.T) {
	missing := config.Postgres{SocketDir: t.TempDir(), Port: 5432, Database: "armadarr", Username: "armadarr"}
	s := start(t, missing)

	if err := s.exitError(t); !strings.Contains(err.Error(), missing.SocketDir) {
		t.Fatalf("run error = %v, want it to name the socket", err)
	}
}

func TestStartupRequiresFFprobeBeforeOpeningDatabase(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	missing := config.Postgres{SocketDir: t.TempDir(), Port: 5432, Database: "armadarr", Username: "armadarr"}
	s := start(t, missing)
	if err := s.exitError(t); !strings.Contains(err.Error(), "ffprobe") {
		t.Fatalf("run error = %v, want it to name ffprobe", err)
	}
}

func TestStartupRequiresFFmpegBeforeOpeningDatabase(t *testing.T) {
	bin := t.TempDir()
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(probe, filepath.Join(bin, "ffprobe")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	missing := config.Postgres{SocketDir: t.TempDir(), Port: 5432, Database: "armadarr", Username: "armadarr"}
	if err := start(t, missing).exitError(t); !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("startup error = %v, want missing ffmpeg", err)
	}
}

func TestServesOnlyAfterPendingMigrationCommits(t *testing.T) {
	db := dbtest.NewUnmigrated(t)
	observer, err := database.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(observer.Close)
	holder, err := observer.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_lock($1)", fixtureLock); err != nil {
		t.Fatal(err)
	}
	useMigrations(t, fstest.MapFS{"99999_held.sql": {Data: fmt.Appendf(nil, `-- +goose Up
SELECT pg_advisory_xact_lock(%d);
CREATE TABLE fixture (id int);
INSERT INTO fixture VALUES (1);
`, fixtureLock)}})

	app := start(t, db)
	waiting := fmt.Sprintf("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND objid = %d AND NOT granted", fixtureLock)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var n int
		if err := observer.QueryRow(t.Context(), waiting).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the fixture migration never started")
		}
	}
	app.assertNotServing(t)

	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_unlock($1)", fixtureLock); err != nil {
		t.Fatal(err)
	}
	waitHealthy(t, app.health, app.done)
	var rows int
	if err := observer.QueryRow(t.Context(), "SELECT count(*) FROM fixture").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("fixture rows = %d, want 1", rows)
	}
}

func TestExitsWhenMigrationFails(t *testing.T) {
	useMigrations(t, fstest.MapFS{"99999_failing.sql": {Data: []byte("-- +goose Up\nSELECT 1/0;\n")}})
	socket, notifications := listenNotify(t)
	s := startWithEnv(t, dbtest.NewUnmigrated(t), unavailableGuide, map[string]string{"NOTIFY_SOCKET": socket})

	if err := s.exitError(t); !strings.Contains(err.Error(), "migrate") {
		t.Fatalf("run error = %v, want the migration failure", err)
	}
	if got, ok := readNotification(t, notifications, 0); ok {
		t.Fatalf("systemd was notified %q after a failed startup", got)
	}
}

func TestNotifiesSystemdOnceServing(t *testing.T) {
	socket, notifications := listenNotify(t)
	app := startWithEnv(t, dbtest.NewUnmigrated(t), unavailableGuide, map[string]string{"NOTIFY_SOCKET": socket})

	got, ok := readNotification(t, notifications, 10*time.Second)
	if !ok || got != "READY=1" {
		t.Fatalf("notification = %q, %v, want READY=1", got, ok)
	}
	if _, err := app.health.Check(t.Context(), &armadarrv1.CheckRequest{}); err != nil {
		t.Fatalf("health check right after READY=1: %v", err)
	}
}

// listenNotify stands in for systemd's notification socket.
func listenNotify(t *testing.T) (string, *net.UnixConn) {
	t.Helper()
	dir, err := os.MkdirTemp("", "sd") //nolint:usetesting // t.TempDir can exceed the ~100-byte Unix socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "notify")
	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return path, conn
}

func readNotification(t *testing.T, conn *net.UnixConn, wait time.Duration) (string, bool) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 256)
	size, err := conn.Read(buf)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(buf[:size]), true
}
