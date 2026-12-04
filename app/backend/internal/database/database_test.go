package database_test

import (
	"net"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
)

func open(t *testing.T, cfg config.Postgres) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestOpenConnectsOverSocketOnNonDefaultPort(t *testing.T) {
	cfg := dbtest.New(t)
	if cfg.Port == 5432 {
		t.Fatalf("test cluster port = 5432, want a non-default port")
	}
	open(t, cfg)
}

func TestOpenFailsWithoutSocketEvenWhenEnvironmentNamesTCPHosts(t *testing.T) {
	t.Setenv("PGHOST", "127.0.0.1,localhost")
	t.Setenv("PGPORT", "bogus")
	cfg := config.Postgres{SocketDir: t.TempDir(), Port: 5432, Database: "armadarr", Username: "armadarr"}

	pool, err := database.Open(t.Context(), cfg)
	if err == nil {
		pool.Close()
		t.Fatal("Open succeeded without a socket")
	}
	if !strings.Contains(err.Error(), cfg.SocketDir) || strings.Contains(err.Error(), "127.0.0.1") ||
		strings.Contains(err.Error(), "localhost") {
		t.Fatalf("Open error = %v, want only the socket in %s tried", err, cfg.SocketDir)
	}
}

func TestOpenRejectsHostThatIsNotOneSocketDirectory(t *testing.T) {
	// Either host would connect if Open passed it on: TCP to this listener, or the first socket.
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	dialed := make(chan struct{}, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			dialed <- struct{}{}
			_ = conn.Close()
		}
	}()
	live := dbtest.New(t)
	tcp := live
	tcp.SocketDir, tcp.Port = "127.0.0.1", listener.Addr().(*net.TCPAddr).AddrPort().Port()
	list := live
	list.SocketDir += ",/tmp"

	for _, cfg := range []config.Postgres{tcp, list} {
		if pool, err := database.Open(t.Context(), cfg); err == nil {
			pool.Close()
			t.Errorf("Open(%q) succeeded, want an error", cfg.SocketDir)
		}
	}
	select {
	case <-dialed:
		t.Error("Open dialed TCP")
	default:
	}
}
