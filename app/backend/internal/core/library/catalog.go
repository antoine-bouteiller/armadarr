// Package library owns the catalog of movies and series on disk.
package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// MediaKind describes the media held by a root folder or title.
type MediaKind string

// The kinds that can be registered as library roots.
const (
	MediaMovie  MediaKind = "movie"
	MediaSeries MediaKind = "series"
)

// Errors returned for invalid arguments, missing entries, duplicates and failed preconditions.
var (
	ErrInvalidArgument    = errors.New("invalid library argument")
	ErrNotFound           = errors.New("library entry not found")
	ErrAlreadyExists      = errors.New("library entry already exists")
	ErrFailedPrecondition = errors.New("library precondition failed")
	ErrRootUnavailable    = errors.New("library root is unavailable")
)

// Dependencies supplies the library's external providers, issue store and clock.
// A nil TaskStore uses the catalog's pool. A nil Now uses the system clock.
type Dependencies struct {
	Metadata             Metadata
	Episodes             EpisodeSource
	Prober               Prober
	TaskStore            *tasks.Store
	RemoveSeasonReporter *tasks.Reporter
	Now                  func() time.Time
	// Published is called once per publication after commit, outside the catalog lock.
	// It must not block. Nil disables notification.
	Published func()
}

// Library coordinates access to the catalog.
type Library struct {
	store                *Store
	metadata             Metadata
	episodes             EpisodeSource
	prober               Prober
	taskStore            *tasks.Store
	removeSeasonReporter *tasks.Reporter
	now                  func() time.Time
	published            func()
	scanJob              *tasks.Handle
	refreshJob           *tasks.Handle
	mu                   sync.Mutex // Shared by catalog mutations, scan reconciliation and metadata refresh.
	probeMu              sync.Mutex // Probes run one at a time, outside mu.
}

// New returns the library on store with the given dependencies.
func New(store *Store, deps Dependencies) *Library {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.TaskStore == nil {
		deps.TaskStore = tasks.NewStore(store.pool)
	}
	if deps.RemoveSeasonReporter == nil {
		deps.RemoveSeasonReporter = deps.TaskStore.Reporter(removeSeasonIssueSource)
	}
	return &Library{
		store: store, metadata: deps.Metadata, episodes: deps.Episodes, prober: deps.Prober,
		taskStore: deps.TaskStore, removeSeasonReporter: deps.RemoveSeasonReporter, now: deps.Now, published: deps.Published,
	}
}

// RegisterJobs registers the scan and metadata refresh before the task manager starts.
func (l *Library) RegisterJobs(manager *tasks.Manager) {
	l.scanJob = manager.Register(tasks.Job{Name: scanTaskName, Schedule: scanSchedule, Run: l.scan})
	l.refreshJob = manager.Register(tasks.Job{Name: refreshTaskName, Schedule: refreshSchedule, Run: l.refresh})
}

// AddRootFolder registers the resolved path of a writable, non-overlapping directory.
func (l *Library) AddRootFolder(ctx context.Context, kind MediaKind, path string) (RootFolder, error) {
	if kind != MediaMovie && kind != MediaSeries {
		return RootFolder{}, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, kind)
	}
	if !filepath.IsAbs(path) {
		return RootFolder{}, fmt.Errorf("%w: root path must be absolute", ErrInvalidArgument)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return RootFolder{}, fmt.Errorf("%w: resolve root %q: %w", ErrInvalidArgument, path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return RootFolder{}, fmt.Errorf("%w: inspect root %q: %w", ErrInvalidArgument, resolved, err)
	}
	if !info.IsDir() {
		return RootFolder{}, fmt.Errorf("%w: root %q is not a directory", ErrInvalidArgument, resolved)
	}

	paths, err := l.store.listRootPaths(ctx)
	if err != nil {
		return RootFolder{}, err
	}
	for _, existing := range paths {
		oldInfo, statErr := os.Stat(existing)
		if resolved == existing || (statErr == nil && os.SameFile(info, oldInfo)) {
			return RootFolder{}, fmt.Errorf("%w: root %q", ErrAlreadyExists, existing)
		}
		// Keep the registered boundary even if that root is offline. Also check directory
		// identities so aliases (including case variations) cannot hide an overlap.
		if pathBelow(existing, resolved) || pathBelow(resolved, existing) ||
			(statErr == nil && (hasAncestor(resolved, oldInfo) || hasAncestor(existing, info))) {
			return RootFolder{}, fmt.Errorf("%w: root %q overlaps %q", ErrInvalidArgument, resolved, existing)
		}
	}
	const writeAndSearch = 2 | 1 // POSIX W_OK | X_OK
	if err := syscall.Access(resolved, writeAndSearch); err != nil {
		return RootFolder{}, fmt.Errorf("%w: root %q is not writable: %w", ErrInvalidArgument, resolved, err)
	}
	root, err := l.store.insertRootFolder(ctx, kind, resolved)
	if err == nil && l.scanJob != nil {
		l.scanJob.Request()
	}
	return root, err
}

func pathBelow(parent, child string) bool {
	sep := string(filepath.Separator)
	return strings.HasPrefix(child, strings.TrimSuffix(parent, sep)+sep)
}

func hasAncestor(child string, ancestor fs.FileInfo) bool {
	resolved, err := filepath.EvalSymlinks(child)
	if err != nil {
		return false
	}
	for child = resolved; filepath.Dir(child) != child; {
		child = filepath.Dir(child)
		if info, err := os.Stat(child); err == nil && os.SameFile(info, ancestor) {
			return true
		}
	}
	return false
}

// ListRootFolders returns the registered roots and their catalogued title counts.
func (l *Library) ListRootFolders(ctx context.Context) ([]RootFolder, error) {
	return l.store.listRootFolders(ctx)
}

// TitleFiles identifies a catalog title and its current media files.
type TitleFiles struct {
	Kind             MediaKind
	ID               int32
	TMDBID           int32
	TVDBID           int32  // Zero for a movie.
	OriginalLanguage string // The operator override, if set, otherwise the provider language.
	Path             string // Title folder.
	Files            []TitleFile
}

// TitleFile is a catalog file's path, size and timestamps.
type TitleFile struct {
	ID             int32
	Path           string
	SizeBytes      int64
	ModifiedAt     time.Time
	AddedAt        time.Time
	SidecarAddedAt time.Time // Latest sidecar addition, or zero without sidecars.
}

// ListTitleFiles returns all titles, including those without files.
func (l *Library) ListTitleFiles(ctx context.Context) ([]TitleFiles, error) {
	rows, err := l.store.queries.ListTitleFiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list title files: %w", err)
	}
	var titles []TitleFiles
	var title *TitleFiles
	for _, row := range rows {
		kind := MediaKind(row.Kind)
		if title == nil || title.Kind != kind || title.ID != row.ID {
			titles = append(titles, TitleFiles{
				Kind: kind, ID: row.ID, TMDBID: row.TmdbID, TVDBID: row.TvdbID,
				OriginalLanguage: row.OriginalLanguage, Path: row.Path,
			})
			title = &titles[len(titles)-1]
		}
		if row.FileID != nil {
			title.Files = append(title.Files, TitleFile{
				ID: *row.FileID, Path: *row.FilePath, SizeBytes: *row.SizeBytes,
				ModifiedAt: row.ModifiedAt.Time, AddedAt: row.AddedAt.Time, SidecarAddedAt: row.SidecarAddedAt.Time,
			})
		}
	}
	return titles, nil
}

// GetAddDefaults separates stored choices from the defaults applied to new titles.
func (l *Library) GetAddDefaults(ctx context.Context) (configured, effective AddDefaults, err error) {
	return l.store.getAddDefaults(ctx)
}

// UpdateAddDefaults replaces the stored add settings.
func (l *Library) UpdateAddDefaults(ctx context.Context, defaults AddDefaults) error {
	switch availability := defaults.Movie.MinimumAvailability; availability {
	case "", AvailabilityAnnounced, AvailabilityInCinemas, AvailabilityReleased:
	default:
		return fmt.Errorf("%w: unknown minimum availability %q", ErrInvalidArgument, availability)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.store.setAddDefaults(ctx, defaults)
}
