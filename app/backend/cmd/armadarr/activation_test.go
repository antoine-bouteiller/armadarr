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

	"connectrpc.com/connect"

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
	fd, err := unix.File()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fd.Close() })
	db := databaseEnv(dbtest.New(t))

	t.Run("requires admin host", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		out, err := activatedProcess(ctx, binary, "", fd, db).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "ARMADARR_ADMIN_HOST is required") {
			t.Fatalf("start without admin host: %v\n%s", err, out)
		}
	})

	var logs bytes.Buffer
	public := net.JoinHostPort("127.0.0.1", strconv.Itoa(freePort(t)))
	cmd := activatedProcess(t.Context(), binary, "armadarr.home", fd, db)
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
	if err := fd.Close(); err != nil {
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
	health := armadarrv1connect.NewHealthServiceClient(httpClient, "http://armadarr.home/api")
	session := armadarrv1connect.NewSessionServiceClient(httpClient, "http://armadarr.home/api")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	fail := func(what string, err error) {
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("%s over inherited socket: %v (process: %v)\n%s", what, err, exitErr, &logs)
	}
	// Caddy has already admitted the owner, and may omit X-Forwarded-For.
	checkReq := connect.NewRequest(&armadarrv1.CheckRequest{})
	checkReq.Header().Set("Tailscale-User", "Ana@Example.com")
	res, err := health.Check(ctx, checkReq)
	if err != nil {
		fail("Check", err)
	}
	if res.Msg.GetStatus() != armadarrv1.Status_STATUS_OK {
		t.Fatalf("Check = %v, want STATUS_OK", res.Msg)
	}
	sessionReq := connect.NewRequest(&armadarrv1.GetSessionRequest{})
	sessionReq.Header().Set("Tailscale-User", "Ana@Example.com")
	got, err := session.GetSession(ctx, sessionReq)
	if err != nil {
		fail("GetSession", err)
	}
	if got.Msg.GetSurface() != armadarrv1.Surface_SURFACE_PRIVATE || got.Msg.GetLogin() != "Ana@Example.com" {
		t.Fatalf("GetSession = %v, want private and the full login", got.Msg)
	}
	_, err = health.Check(ctx, connect.NewRequest(&armadarrv1.CheckRequest{}))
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

func activatedProcess(ctx context.Context, binary, host string, fd *os.File, db map[string]string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", `LISTEN_PID=$$ exec "$ARMADARR_TEST_BINARY"`)
	cmd.Env = append(os.Environ(), "ARMADARR_TEST_BINARY="+binary,
		"LISTEN_FDS=1", "LISTEN_FDNAMES=private", "ARMADARR_DEV_LISTEN=", "ARMADARR_PUBLIC_LISTEN=",
		"ARMADARR_ADMIN_HOST="+host, "ARMADARR_ADMIN_LOGINS=", "ARMADARR_TAILSCALE_SOCKET=",
	)
	for k, v := range db {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.ExtraFiles = []*os.File{fd}
	return cmd
}
