// Package dbtest runs a disposable PostgreSQL cluster for tests.
package dbtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
)

// port is not 5432 so tests exercise a non-default POSTGRES_PORT. TCP is disabled, so it only
// names the socket file and clusters of parallel test binaries do not collide.
const port = 54329

const (
	superuser = "postgres"
	template  = "migrated_template"
)

var (
	mu      sync.Mutex
	running *cluster
	failed  error
)

type cluster struct {
	dir   string
	admin *pgxpool.Pool
	// release is the write end of the reaper's stdin. The kernel closes it when this process
	// exits, so a killed or timed-out test binary still stops its cluster.
	release  *os.File
	reaper   *exec.Cmd
	migrated bool
	next     int
}

// reap waits for stdin to close, then stops the cluster in $1 and removes it.
const reap = `read -r _
if [ -f "$1/data/postmaster.pid" ] && ! pg_ctl -D "$1/data" -m immediate -w stop >"$1/stop.log" 2>&1; then
  exit 1
fi
rm -rf "$1"`

// Main runs the tests and then stops the cluster if one started. Call it from TestMain.
func Main(m *testing.M) {
	code := m.Run()
	mu.Lock()
	if running != nil {
		if err := running.stop(); err != nil {
			fmt.Fprintln(os.Stderr, "dbtest:", err)
			code = max(code, 1)
		}
		running = nil
	}
	mu.Unlock()
	os.Exit(code)
}

// New returns the settings of a new database cloned from a migrated template.
func New(t testing.TB) config.Postgres {
	t.Helper()
	return create(t, true)
}

// NewUnmigrated returns the settings of a new database without migrations.
func NewUnmigrated(t testing.TB) config.Postgres {
	t.Helper()
	return create(t, false)
}

func create(t testing.TB, migrated bool) config.Postgres {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	if running == nil && failed == nil {
		running, failed = start()
	}
	if failed != nil {
		t.Fatalf("dbtest: %v", failed)
	}
	instance := running
	ctx := context.Background()
	source := "template1"
	if migrated {
		if !instance.migrated {
			if err := instance.migrateTemplate(ctx); err != nil {
				t.Fatalf("dbtest: %v", err)
			}
			instance.migrated = true
		}
		source = template
	}
	instance.next++
	name := "test_" + strconv.Itoa(instance.next)
	if _, err := instance.admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE "+source); err != nil {
		t.Fatalf("dbtest: create database: %v", err)
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if running == instance {
			if _, err := instance.admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
				t.Errorf("dbtest: drop database: %v", err)
			}
		}
	})
	return instance.settings(name)
}

func (c *cluster) settings(name string) config.Postgres {
	return config.Postgres{SocketDir: c.dir, Port: port, Database: name, Username: superuser}
}

func (c *cluster) migrateTemplate(ctx context.Context) error {
	if _, err := c.admin.Exec(ctx, "CREATE DATABASE "+template); err != nil {
		return fmt.Errorf("create template: %w", err)
	}
	pool, err := database.Open(ctx, c.settings(template))
	if err != nil {
		return err
	}
	// A database cannot be cloned while another session is connected to it.
	defer pool.Close()
	return database.Migrate(ctx, pool)
}

func start() (*cluster, error) {
	for _, tool := range []string{"initdb", "pg_ctl"} {
		if _, err := exec.LookPath(tool); err != nil {
			return nil, fmt.Errorf("%s not found; run the tests in the Nix dev shell: %w", tool, err)
		}
	}
	// Darwin limits Unix socket paths to 103 bytes, and its default TMPDIR is long.
	base := os.TempDir()
	if len(base) > 60 {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "pg")
	if err != nil {
		return nil, err
	}
	instance := &cluster{dir: dir}
	if err := instance.watch(); err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	if err := instance.init(); err != nil {
		return nil, errors.Join(err, instance.stop())
	}
	admin, err := database.Open(context.Background(), instance.settings("postgres"))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("connect: %w", err), instance.stop())
	}
	instance.admin = admin
	return instance, nil
}

func (c *cluster) data() string { return filepath.Join(c.dir, "data") }

func (c *cluster) watch() error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	//nolint:gosec,noctx // a fixed script on the directory this package created
	cmd := exec.Command("sh", "-c", reap, "sh", c.dir)
	cmd.Stdin = reader
	// Outside the terminal's process group, so Ctrl-C does not kill it before the test binary exits.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return errors.Join(err, writer.Close())
	}
	c.release, c.reaper = writer, cmd
	return nil
}

func (c *cluster) init() error {
	if err := command("initdb", "-D", c.data(), "-U", superuser, "-A", "trust", "-E", "UTF8",
		"--no-sync", "--no-instructions"); err != nil {
		return err
	}
	conf := fmt.Sprintf("listen_addresses = ''\nunix_socket_directories = '%s'\nport = %d\n"+
		"fsync = off\nsynchronous_commit = off\nfull_page_writes = off\n", strings.ReplaceAll(c.dir, "'", "''"), port)
	f, err := os.OpenFile(filepath.Join(c.data(), "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(conf)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	log := filepath.Join(c.dir, "postgres.log")
	if err := command("pg_ctl", "-D", c.data(), "-l", log, "-w", "start"); err != nil {
		logged, _ := os.ReadFile(log) //nolint:gosec // written by pg_ctl in our temporary directory
		return fmt.Errorf("%w\n%s", err, logged)
	}
	return nil
}

func (c *cluster) stop() error {
	if c.admin != nil {
		c.admin.Close()
	}
	_ = c.release.Close()
	if err := c.reaper.Wait(); err != nil {
		logged, _ := os.ReadFile(filepath.Join(c.dir, "stop.log")) //nolint:gosec // written by the reaper in our temporary directory
		return fmt.Errorf("pg_ctl stop: %w\n%s\nkept %s for the running cluster", err, logged, c.dir)
	}
	return nil
}

func command(name string, args ...string) error {
	//nolint:gosec,noctx // fixed PostgreSQL tools on paths this package creates
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", name, err, out)
	}
	return nil
}
