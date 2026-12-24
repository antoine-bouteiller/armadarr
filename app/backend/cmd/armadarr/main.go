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
	"os/exec"
	"os/signal"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/auth"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients/qbittorrent"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/importing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/eztv"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/knaben"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/limetorrents"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/nyaa"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/torznab"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers/yggreborn"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/notifications"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/rss"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/system"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/titlelabel"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/byparr"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
	plexapi "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/telegram"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tvdb"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/vad"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/server"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/downloads"
	grabbingservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/grabbing"
	indexerservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/indexers"
	issueservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/issues"
	libraryservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/library"
	plexservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/plex"
	profileservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/profiles"
	requestservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitleproviders"
	subtitleservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/subtitletranslation"
	systemservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/system"
	taskservice "github.com/antoine-bouteiller/armadarr/app/backend/internal/services/tasks"
	"github.com/antoine-bouteiller/armadarr/app/frontend"
)

const shutdownTimeout = 30 * time.Second

// defaultMemoryLimit is a soft target: past it the garbage collector runs more often.
const defaultMemoryLimit = 256 << 20

// migrate is replaced by startup tests that apply fixture migrations.
var migrate = database.Migrate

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

func speechDetector(model string) check.VAD {
	if model == "" {
		slog.Warn("subtitle timing unavailable: ARMADARR_VAD_MODEL is not configured")
		return nil
	}
	path, err := exec.LookPath("armadarr-silero-vad")
	if err != nil {
		slog.Warn("subtitle timing unavailable", "error", err)
		return nil
	}
	return vad.New(path, model)
}

func run(ctx context.Context, getenv func(string) string) error {
	return runWithGuide(ctx, getenv, func(ctx context.Context) (*trash.Guide, error) {
		return trash.Download(ctx, http.DefaultClient, trash.URL)
	})
}

func runWithGuide(ctx context.Context, getenv func(string) string, downloadGuide func(context.Context) (*trash.Guide, error)) error {
	applyMemoryLimit(getenv)
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	probePath, err := exec.LookPath("ffprobe")
	if err != nil {
		return fmt.Errorf("ffprobe is required: %w", err)
	}
	encoderPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("ffmpeg is required: %w", err)
	}
	client, err := frontend.Client()
	if err != nil {
		return err
	}
	if _, err := fs.Stat(client, "index.html"); err != nil {
		slog.Warn("client is not built: run `pnpm build` before `go build`")
	}

	pool, err := database.Open(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	// Deferred first, so it closes after the servers have shut down.
	defer pool.Close()
	if err := migrate(ctx, pool); err != nil {
		return err
	}

	cipher, err := secrets.New(cfg.EncryptionKey)
	if err != nil {
		return err
	}
	store := downloadclients.NewStore(pool, cipher)
	drivers := []downloadclients.Driver{qbittorrent.Driver{}}
	taskStore := tasks.NewStore(pool)
	queue := downloadclients.NewQueue(store, drivers, taskStore.Reporter("downloads.poller"))
	downloadsService := downloads.New(store, queue, drivers)
	manager := tasks.NewManager(taskStore)
	sources := indexers.Clients{Direct: http.DefaultClient, Solving: &http.Client{Transport: byparr.NewTransport(nil, cfg.Byparr.URL, cfg.Byparr.MaxTimeout)}}
	indexerStore := indexers.NewStore(pool, cipher)
	indexerDrivers := []indexers.Driver{eztv.Driver{}, knaben.Driver{}, limetorrents.Driver{}, nyaa.Driver{}, yggreborn.Driver{}, torznab.Driver{}}
	indexerDomain := indexers.New(indexerStore, indexerDrivers, sources, taskStore.Reporter("indexers.calls"), manager)
	profileStore := profiles.NewStore(pool)
	profileSync, err := profiles.RegisterSync(ctx, manager, profileStore, downloadGuide)
	if err != nil {
		return err
	}
	probe := ffprobe.New(probePath)
	tmdbClient := tmdb.New(cfg.TMDB.URL, cfg.TMDB.Token)
	episodes := library.NewTVDBEpisodeSource(tvdb.New(cfg.TVDB.URL, cfg.TVDB.APIKey, cfg.TVDB.PIN))
	catalog := library.New(library.NewStore(pool), library.Dependencies{
		Metadata:             library.NewTMDBMetadata(tmdbClient),
		Episodes:             episodes,
		Prober:               probe,
		TaskStore:            taskStore,
		RemoveSeasonReporter: taskStore.Reporter("library.remove_season"),
		Published:            func() { manager.Request("plex.sync") },
	})
	if err := catalog.RecoverPublications(ctx); err != nil {
		return fmt.Errorf("recover library publications: %w", err)
	}
	catalog.RegisterJobs(manager)
	plexHTTP := &http.Client{Timeout: 30 * time.Second}
	plexDomain := plex.New(pool, cipher, plexapi.New("https://plex.tv", plexHTTP), plexHTTP)
	plexDomain.RegisterJobs(manager, catalog)
	accounts := providers.New(providers.NewStore(pool, cipher), []providers.Driver{providers.OpenSubtitlesDriver{}, providers.GestdownDriver{}},
		providers.Clients{Direct: http.DefaultClient})
	translators := translate.NewProviders(pool, settings.NewTranslationStore(pool, cipher), http.DefaultClient)
	subtitleDomain := subtitles.New(pool, catalog, accounts, translators, speechDetector(cfg.VADModel))
	subtitleDomain.RegisterJobs(manager)
	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()
	worker := transcoding.NewWorker(workCtx)
	defer worker.Close()
	preparer := transcoding.NewPreparer(probe, ffmpeg.New(encoderPath))
	transcoding.NewLibraryJob(catalog, taskStore, worker, preparer).Register(manager)
	tracker := activity.NewStore(pool)
	importer := importing.New(cfg.DownloadRoot, pool, catalog, tracker, queue, profileStore, worker, preparer)
	downloadsService.SetImportActions(importer)
	grabber := grabbing.New(pool, indexerDomain, store, queue, tracker)
	queue.SetActivity(tracker, grabber.IdentifyPoll)
	grabber.Register(manager)
	rss.New(indexerDomain, grabber, manager)
	approvalSearches := &approvalSearchQueue{wake: make(chan struct{}, 1)}
	requestDomain := requests.New(pool, catalog, catalog, tmdbClient, episodes, plexDomain.WebURL, approvalSearches.enqueue)
	sessionService := server.SessionService(users.New(pool), func(ctx context.Context) (bool, error) {
		defaults, err := requestDomain.Defaults(ctx)
		return defaults.AutoApprove, err
	})
	services := []server.Service{
		server.HealthService(), sessionService, downloadsService.Register, downloadsService.RegisterActivity,
		grabbingservice.New(grabber).Register, plexservice.New(plexDomain).Register,
		indexerservice.New(indexerDomain, indexerStore, sources).Register,
		taskservice.New(manager).Register, issueservice.New(taskStore, titlelabel.NewResolver(pool)).Register,
		subtitleservice.New(subtitleDomain).Register, subtitleproviders.New(accounts).Register, subtitletranslation.New(translators).Register,
		profileservice.New(profileStore, profileSync).Register, libraryservice.New(catalog, grabber).Register,
		requestservice.New(requestDomain).Register, systemservice.New(system.NewHost()).Register,
	}
	private, err := openPrivate(ctx, cfg)
	if err != nil {
		return err
	}
	defer private.Close()
	var admin auth.Verifier
	if cfg.DevListen != "" {
		slog.Warn("development listener enabled; the admin surface is unauthenticated")
		admin = auth.Dev()
	} else {
		admin = auth.NewCaddy(cfg.AdminHost)
	}
	listeners := []surfaceListener{{"private", private, server.Private(client, admin, services)}}
	if cfg.PublicListen != "" {
		public, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.PublicListen)
		if err != nil {
			return fmt.Errorf("ARMADARR_PUBLIC_LISTEN: %w", err)
		}
		defer public.Close()
		transport := http.DefaultTransport.(*http.Transport).Clone()
		defer transport.CloseIdleConnections()
		access := auth.NewAccess(cfg.Access, &http.Client{Transport: transport})
		listeners = append(listeners, surfaceListener{"public", public, server.Public(client, access, services)})
	}
	managerDone := make(chan error, 1)
	go func() {
		managerErr := manager.Run(workCtx)
		if errors.Is(managerErr, context.Canceled) && workCtx.Err() != nil {
			managerErr = nil
		}
		managerDone <- managerErr
		cancelWork()
	}()
	queueDone := make(chan error, 1)
	go func() { queueDone <- queue.Run(workCtx) }()
	select {
	case err := <-queueDone:
		cancelWork()
		return errors.Join(err, <-managerDone)
	case <-queue.Ready():
	}
	var chat *telegram.Client
	if cfg.Telegram.BotToken != "" {
		chat = telegram.New(cfg.Telegram.BotToken, cfg.Telegram.ChatID, nil)
	}
	var workers sync.WaitGroup
	workers.Go(func() { approvalSearches.run(workCtx, grabber) })
	workers.Go(func() { importer.Run(workCtx) })
	workers.Go(func() { notifications.Run(workCtx, pool, chat) })
	defer func() { cancelWork(); workers.Wait() }()
	if err := notifyReady(cfg.NotifySocket); err != nil {
		cancelWork()
		return errors.Join(err, <-queueDone, <-managerDone)
	}
	err = serve(workCtx, listeners)
	cancelWork()
	return errors.Join(err, <-queueDone, <-managerDone)
}

func openPrivate(ctx context.Context, cfg config.Config) (net.Listener, error) {
	if cfg.DevListen != "" {
		listener, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.DevListen)
		if err != nil {
			return nil, fmt.Errorf("ARMADARR_DEV_LISTEN: %w", err)
		}
		return listener, nil
	}
	file := os.NewFile(cfg.PrivateFD, "private")
	defer file.Close() // FileListener duplicates the descriptor.
	listener, err := net.FileListener(file)
	if err != nil {
		return nil, fmt.Errorf("LISTEN_FDS private socket: %w", err)
	}
	return listener, nil
}

type surfaceListener struct {
	name     string
	listener net.Listener
	handler  http.Handler
}

func serve(ctx context.Context, listeners []surfaceListener) error {
	servers := make([]*http.Server, 0, len(listeners))
	served := make(chan error, len(listeners))
	for _, listener := range listeners {
		srv := &http.Server{Handler: listener.handler, ReadHeaderTimeout: 10 * time.Second}
		servers = append(servers, srv)
		go func() {
			slog.Info("listening", "surface", listener.name, "address", listener.listener.Addr().String())
			err := srv.Serve(listener.listener)
			if errors.Is(err, http.ErrServerClosed) {
				served <- nil
			} else {
				served <- fmt.Errorf("serve %s: %w", listener.name, err)
			}
		}()
	}

	var err error
	pending := len(servers)
	select {
	case err = <-served:
		pending--
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	stopped := make(chan error, len(servers))
	for _, srv := range servers {
		go func() {
			if err := srv.Shutdown(shutdownCtx); err != nil {
				stopped <- errors.Join(fmt.Errorf("shutdown: %w", err), srv.Close())
			} else {
				stopped <- nil
			}
		}()
	}
	for range servers {
		err = errors.Join(err, <-stopped)
	}
	for range pending {
		err = errors.Join(err, <-served)
	}
	return err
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
