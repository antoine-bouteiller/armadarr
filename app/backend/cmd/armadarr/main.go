// Command armadarr runs the Armadarr server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	"github.com/antoine-bouteiller/armadarr/app/frontend"
)

const shutdownTimeout = 30 * time.Second

// defaultMemoryLimit is a soft target: past it the garbage collector runs more often.
const defaultMemoryLimit = 256 << 20

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Getenv)
	stop()
	if err != nil {
		slog.Error("armadarr stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string) error {
	applyMemoryLimit(getenv)
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	client, err := frontend.Client()
	if err != nil {
		return err
	}
	if _, err := fs.Stat(client, "index.html"); err != nil {
		slog.Warn("client is not built: run `pnpm build` before `go build`")
	}

	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           server.Handler(client),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.Port)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// applyMemoryLimit sets defaultMemoryLimit unless GOMEMLIMIT already set one.
func applyMemoryLimit(getenv func(string) string) {
	if getenv("GOMEMLIMIT") != "" {
		slog.Info("memory limit from GOMEMLIMIT", "limit", getenv("GOMEMLIMIT"))
		return
	}
	debug.SetMemoryLimit(defaultMemoryLimit)
	slog.Info("memory limit set; GOMEMLIMIT overrides it", "limit_mib", defaultMemoryLimit>>20)
}
