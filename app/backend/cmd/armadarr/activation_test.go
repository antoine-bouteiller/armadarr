package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	armadarrv1 "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestServesHealthOnInheritedPrivateSocket(t *testing.T) {
	// Darwin limits Unix socket paths to 103 bytes.
	t.Setenv("TMPDIR", "/tmp")
	dir := t.TempDir()
	binary := filepath.Join(dir, "armadarr")
	build := exec.CommandContext(t.Context(), "sh", "-c", `exec go build -o "$ARMADARR_TEST_BINARY" .`)
	build.Env = append(os.Environ(), "ARMADARR_TEST_BINARY="+binary)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build armadarr: %v\n%s", err, out)
	}

	private := filepath.Join(dir, "private.sock")
	listener, err := new(net.ListenConfig).Listen(t.Context(), "unix", private)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	unix := listener.(*net.UnixListener)
	unix.SetUnlinkOnClose(false)
	socket, err := unix.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = socket.Close() })
	settings := dbtest.New(t)
	pool, err := database.Open(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// This binary must exercise inherited sockets without downloading the live guide.
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO trash_guide_indexes VALUES ('movie', 'fixture', 1, '{}', now()), ('series', 'fixture', 1, '{}', now());
		INSERT INTO task_runs (name, started_at, finished_at, failures) VALUES ('profiles.sync', now(), now(), 0);`); err != nil {
		t.Fatal(err)
	}
	db := databaseEnv(settings)

	t.Run("requires admin host", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out, err := activatedProcess(ctx, binary, "", socket, db).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "ARMADARR_ADMIN_HOST is required") {
			t.Fatalf("start without admin host: %v\n%s", err, out)
		}
	})

	transaction, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = transaction.Rollback(t.Context()) }()
	if _, err := transaction.Exec(t.Context(), `LOCK TABLE task_runs IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	public := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	cmd := activatedProcess(t.Context(), binary, "armadarr.home", socket, db)
	cmd.Env = append(cmd.Env, "ARMADARR_PUBLIC_LISTEN="+public,
		"ARMADARR_ACCESS_TEAM_DOMAIN=https://example.cloudflareaccess.com", "ARMADARR_ACCESS_AUD=armadarr",
	)
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})
	if err := socket.Close(); err != nil {
		t.Fatal(err)
	}
	if err := unix.Close(); err != nil {
		t.Fatal(err)
	}

	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", private)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	httpClient := &http.Client{Transport: transport}
	client := connect.NewClient(connecthttp.NewTransport(httpClient, "http://armadarr.home/api"))
	health := armadarrv1connect.NewHealthServiceClient(client)
	session := armadarrv1connect.NewSessionServiceClient(client)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	fail := func(what string, err error) {
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("%s over inherited socket: %v (process: %v)\n%s", what, err, exitErr, &logs)
	}
	// Caddy has already admitted the owner, and may omit X-Forwarded-For.
	checkCtx, checkInfo := connect.NewClientContext(ctx)
	checkInfo.RequestHeader().Set("Tailscale-User", "Ana@Example.com")
	res, err := health.Check(checkCtx, &armadarrv1.CheckRequest{})
	if err != nil {
		fail("Check", err)
	}
	if res.GetStatus() != armadarrv1.Status_STATUS_OK {
		t.Fatalf("Check = %v, want STATUS_OK", res)
	}
	sessionCtx, sessionInfo := connect.NewClientContext(ctx)
	sessionInfo.RequestHeader().Set("Tailscale-User", "Ana@Example.com")
	got, err := session.GetSession(sessionCtx, &armadarrv1.GetSessionRequest{})
	if err != nil {
		fail("GetSession", err)
	}
	if got.GetSurface() != armadarrv1.Surface_SURFACE_PRIVATE || got.GetLogin() != "Ana@Example.com" {
		t.Fatalf("GetSession = %v, want private and the full login", got)
	}
	_, err = health.Check(ctx, &armadarrv1.CheckRequest{})
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("Check without Tailscale-User error = %v, want unauthenticated", err)
	}

	publicReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+public+"/api"+armadarrv1connect.SessionServiceGetSessionProcedure, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	publicReq.Host = "armadarr.home"
	publicReq.Header.Set("Content-Type", "application/json")
	publicReq.Header.Set("Connect-Protocol-Version", "1")
	publicReq.Header.Set("Tailscale-User", "Ana@Example.com")
	publicRes, err := http.DefaultClient.Do(publicReq)
	if err != nil {
		fail("GetSession over public TCP", err)
	}
	defer publicRes.Body.Close()
	if publicRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("public GetSession with Tailscale-User status = %d, want 401", publicRes.StatusCode)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		if exitErr != nil {
			t.Fatalf("shutdown: %v\n%s", exitErr, &logs)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after SIGTERM")
	}
}

func activatedProcess(ctx context.Context, binary, host string, socket *os.File, db map[string]string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", `LISTEN_PID=$$ exec "$ARMADARR_TEST_BINARY"`)
	cmd.Env = append(os.Environ(), "ARMADARR_TEST_BINARY="+binary,
		"LISTEN_FDS=1", "LISTEN_FDNAMES=private", "ARMADARR_DEV_LISTEN=", "ARMADARR_PUBLIC_LISTEN=",
		"ARMADARR_ADMIN_HOST="+host, "ARMADARR_ADMIN_LOGINS=", "ARMADARR_TAILSCALE_SOCKET=",
	)
	for k, v := range db {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.ExtraFiles = []*os.File{socket}
	return cmd
}
