package library

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// SeasonRemovalPreview describes the exact file set to confirm for season removal.
type SeasonRemovalPreview struct {
	Paths       []string
	Token       string
	SharedVideo bool
}

// PreviewRemoveSeason reads the current inventory for a selected season without changing it.
func (l *Library) PreviewRemoveSeason(ctx context.Context, seriesID, seasonNumber int32) (SeasonRemovalPreview, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	plan, root, err := l.planSeasonRemoval(ctx, seriesID, seasonNumber)
	if err != nil {
		return SeasonRemovalPreview{}, err
	}
	defer root.Close()
	return plan.preview, nil
}

// RemoveSeason deselects the season and removes files from the confirmed preview.
func (l *Library) RemoveSeason(ctx context.Context, seriesID, seasonNumber int32, token string) error {
	return l.removeSeason(ctx, seriesID, seasonNumber, token, (*os.Root).Remove)
}

func (l *Library) removeSeason(ctx context.Context, seriesID, seasonNumber int32, token string, unlink func(*os.Root, string) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	plan, root, err := l.planSeasonRemoval(ctx, seriesID, seasonNumber)
	if err != nil {
		return err
	}
	defer root.Close()
	if token != plan.preview.Token {
		return fmt.Errorf("%w: season removal preview is stale", ErrFailedPrecondition)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Once a confirmed mutation starts, finish all attempts and persist their outcomes even
	// if the caller disconnects. No disk delete happens until deselection succeeds.
	ctx = context.WithoutCancel(ctx)
	if err := l.store.queries.SetSelectedSeasons(ctx, sqlc.SetSelectedSeasonsParams{SeriesID: seriesID, SeasonNumbers: []int32{seasonNumber}, Selected: false}); err != nil {
		return fmt.Errorf("deselect season %d: %w", seasonNumber, err)
	}
	failures := scanIssues{}
	var deletionErrs []error
	for _, file := range plan.files {
		if err := removePreviewedFile(root, file, unlink); err != nil && !errors.Is(err, fs.ErrNotExist) {
			deletionErrs = append(deletionErrs, fmt.Errorf("remove %q: %w", file.path, err))
			failures.set(file.path, "season_delete_failed", map[string]string{"error": err.Error()})
		}
	}
	videos, sidecars, err := l.store.pruneRemovedFiles(ctx, root, plan)
	return errors.Join(errors.Join(deletionErrs...), err, l.clearSubtitleIssues(ctx, seriesID, videos, sidecars),
		l.reportSeasonRemoval(ctx, seriesID, plan.preview.Paths, failures))
}

// Subtitle issues otherwise outlive removed files until the next scheduled subtitle search.
func (l *Library) clearSubtitleIssues(ctx context.Context, seriesID int32, videos []int32, sidecars []string) error {
	if len(videos)+len(sidecars) == 0 {
		return nil
	}
	scope := (refreshTitleID{kind: MediaSeries, id: seriesID}).scope()
	issues, err := l.taskStore.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	gone := make(map[string]bool, len(videos))
	for _, id := range videos {
		gone[strconv.FormatInt(int64(id), 10)] = true
	}
	kept := map[tasks.IssueSource][]tasks.Issue{"subtitles.search": nil, "subtitles.check": nil}
	changed := make(map[tasks.IssueSource]bool)
	for _, issue := range issues {
		if _, ok := kept[issue.Source]; !ok || issue.Scope != scope {
			continue
		}
		if gone[issue.Params["media_file_id"]] || (issue.Source == "subtitles.check" && slices.Contains(sidecars, issue.Subject)) {
			changed[issue.Source] = true
			continue
		}
		kept[issue.Source] = append(kept[issue.Source], issue.Issue)
	}
	for source := range changed {
		err = errors.Join(err, l.taskStore.Reporter(source).Reconcile(ctx, scope, kept[source]))
	}
	return err
}

type removalLink struct {
	EpisodeID, Season, Number, FileID int32
}

type removalRow struct {
	ID   int32
	Path string
}

type seasonRemovalPlan struct {
	preview  SeasonRemovalPreview
	files    []scanFile
	videos   []removalRow
	sidecars []removalRow
}

func (l *Library) planSeasonRemoval(ctx context.Context, seriesID, seasonNumber int32) (seasonRemovalPlan, *os.Root, error) {
	title := refreshTitleID{kind: MediaSeries, id: seriesID}
	path, err := l.store.readTitlePath(ctx, title)
	if err != nil {
		return seasonRemovalPlan{}, nil, err
	}
	seasons, err := l.store.queries.ListSeriesSeasons(ctx, seriesID)
	if err != nil {
		return seasonRemovalPlan{}, nil, err
	}
	i := slices.IndexFunc(seasons, func(season sqlc.ListSeriesSeasonsRow) bool { return season.SeasonNumber == seasonNumber })
	if i < 0 {
		return seasonRemovalPlan{}, nil, fmt.Errorf("%w: season %d of %s", ErrNotFound, seasonNumber, title.scope())
	}
	if !seasons[i].Selected {
		return seasonRemovalPlan{}, nil, fmt.Errorf("%w: season %d is not selected", ErrFailedPrecondition, seasonNumber)
	}
	registered, name, err := l.store.rootForTitle(ctx, MediaSeries, path)
	if err != nil {
		return seasonRemovalPlan{}, nil, err
	}
	if err := l.checkPublication(ctx, registered.ID, name); err != nil {
		return seasonRemovalPlan{}, nil, err
	}
	listing := listRootOnDisk(registered)
	root := listing.open()
	if root == nil {
		return seasonRemovalPlan{}, nil, fmt.Errorf("%w: %q", ErrRootUnavailable, registered.Path)
	}
	inventory, err := seasonRemovalInventory(root, listing, name)
	if err == nil {
		var plan seasonRemovalPlan
		plan, err = l.buildSeasonRemovalPlan(ctx, root, path, seriesID, seasonNumber, inventory)
		if err == nil {
			return plan, root, nil
		}
	}
	_ = root.Close()
	return seasonRemovalPlan{}, nil, fmt.Errorf("preview removal for %q: %w", path, err)
}

func seasonRemovalInventory(root *os.Root, listing *scanRootListing, name string) ([]scanFile, error) {
	before, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) && listing.confirmsAbsent(name) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files, err := inspectTitleInventory(root, name, MediaSeries, before)
	if err != nil {
		return nil, err
	}
	if after, err := root.Lstat(name); err != nil || !os.SameFile(before, after) {
		return nil, fmt.Errorf("title folder %q changed during inventory", name)
	}
	return files, nil
}

func (l *Library) buildSeasonRemovalPlan(ctx context.Context, root *os.Root, path string, seriesID, seasonNumber int32, inventory []scanFile) (seasonRemovalPlan, error) {
	var plan seasonRemovalPlan
	queries := l.store.queries
	episodes, err := queries.ListScanEpisodes(ctx, seriesID)
	if err != nil {
		return plan, err
	}
	affected := make(map[int32]bool)
	for _, episode := range episodes {
		if episode.SeasonNumber == seasonNumber && episode.MediaFileID != nil {
			affected[*episode.MediaFileID] = true
		}
	}
	var links []removalLink
	for _, episode := range episodes {
		var fileID int32
		if episode.MediaFileID != nil {
			fileID = *episode.MediaFileID
		}
		if episode.SeasonNumber == seasonNumber || affected[fileID] {
			links = append(links, removalLink{episode.ID, episode.SeasonNumber, episode.EpisodeNumber, fileID})
		}
	}
	if len(affected) != 0 {
		present, err := l.planSeasonFiles(ctx, root, path, seriesID, inventory, affected, &plan)
		if err != nil {
			return plan, err
		}
		for _, link := range links {
			if link.Season != seasonNumber && present[link.FileID] {
				plan.preview.SharedVideo = true
				break
			}
		}
	}
	err = plan.finish(path, seriesID, seasonNumber, links)
	return plan, err
}

func (l *Library) planSeasonFiles(ctx context.Context, root *os.Root, path string, seriesID int32, inventory []scanFile, affected map[int32]bool, plan *seasonRemovalPlan) (map[int32]bool, error) {
	queries := l.store.queries
	videos, err := queries.ListScanFiles(ctx, sqlc.ListScanFilesParams{SeriesID: &seriesID})
	if err != nil {
		return nil, err
	}
	sidecars, err := queries.ListScanSidecars(ctx, sqlc.ListScanSidecarsParams{SeriesID: &seriesID})
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]scanFile, len(inventory))
	for _, file := range inventory {
		byPath[file.path] = file
	}
	selected := make(map[string]scanFile)
	present := make(map[int32]bool)
	videoDirs := make(map[string][]catalogScanFile)
	for _, video := range videos {
		dir := filepath.Dir(video.Path)
		videoDirs[dir] = append(videoDirs[dir], catalogScanFile{id: video.ID, path: video.Path})
		if !affected[video.ID] {
			continue
		}
		plan.videos = append(plan.videos, removalRow{video.ID, video.Path})
		if err := selectRemovalFile(root, path, video.Path, byPath, selected); err != nil {
			return nil, err
		}
		_, present[video.ID] = selected[video.Path]
	}
	known := make(map[string]bool, len(sidecars))
	for _, sidecar := range sidecars {
		known[sidecar.Path] = true
		if !affected[sidecar.MediaFileID] {
			continue
		}
		plan.sidecars = append(plan.sidecars, removalRow{sidecar.ID, sidecar.Path})
		if err := selectRemovalFile(root, path, sidecar.Path, byPath, selected); err != nil {
			return nil, err
		}
	}
	for _, file := range inventory {
		if known[file.path] || isScanVideo(file.path) {
			continue
		}
		video, sidecar, ok := matchScanSidecar(file.path, videoDirs[filepath.Dir(file.path)])
		if ok && affected[video.id] {
			supported, err := l.store.supportedLanguage(ctx, sidecar.language)
			if err != nil {
				return nil, err
			}
			if supported {
				selected[file.path] = file
			}
		}
	}
	for _, file := range selected {
		plan.files = append(plan.files, file)
	}
	return present, nil
}

// Known rows use their saved association; a complete inventory may omit an ignored name.
func selectRemovalFile(root *os.Root, titlePath, path string, inventory, selected map[string]scanFile) error {
	if file, ok := inventory[path]; ok {
		selected[path] = file
		return nil
	}
	if filepath.Clean(path) != path || !pathBelow(titlePath, path) {
		return fmt.Errorf("file %q is outside title %q", path, titlePath)
	}
	parent, name, err := openScanFileParent(root, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := checkScanFile(parent, name, info); err != nil {
		return err
	}
	selected[path] = scanFile{path, info}
	return nil
}

func (plan *seasonRemovalPlan) finish(path string, seriesID, seasonNumber int32, links []removalLink) error {
	slices.SortFunc(plan.files, func(a, b scanFile) int { return strings.Compare(a.path, b.path) })
	type fileStat struct {
		Path      string
		Size, Sec int64
		Nsec      int
	}
	stats := make([]fileStat, 0, len(plan.files))
	plan.preview.Paths = make([]string, 0, len(plan.files))
	for _, file := range plan.files {
		mtime := file.info.ModTime()
		stats = append(stats, fileStat{file.path, file.info.Size(), mtime.Unix(), mtime.Nanosecond()})
		plan.preview.Paths = append(plan.preview.Paths, file.path)
	}
	bound, err := json.Marshal(struct {
		SeriesID, SeasonNumber int32
		Path                   string
		Links                  []removalLink
		Videos                 []removalRow
		Files                  []fileStat
	}{seriesID, seasonNumber, path, links, plan.videos, stats})
	if err != nil {
		return err
	}
	plan.preview.Token = fmt.Sprintf("%x", sha256.Sum256(bound))
	return nil
}

func removePreviewedFile(root *os.Root, file scanFile, unlink func(*os.Root, string) error) error {
	parent, name, err := openScanFileParent(root, file.path)
	if err != nil {
		return err
	}
	defer parent.Close()
	info, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !sameScanFile(file.info, info) {
		return fmt.Errorf("file changed before deletion")
	}
	return unlink(parent, name)
}

// Returns the video IDs and sidecar paths whose rows were deleted.
func (s *Store) pruneRemovedFiles(ctx context.Context, root *os.Root, plan seasonRemovalPlan) ([]int32, []string, error) {
	var videos, sidecars []int32
	var sidecarPaths []string
	for _, row := range plan.videos {
		if absentScanFile(root, row.Path) {
			videos = append(videos, row.ID)
		}
	}
	for _, row := range plan.sidecars {
		if absentScanFile(root, row.Path) {
			sidecars = append(sidecars, row.ID)
			sidecarPaths = append(sidecarPaths, row.Path)
		}
	}
	if len(videos)+len(sidecars) == 0 {
		return nil, nil, nil
	}
	err := s.withTx(ctx, func(queries *sqlc.Queries) error {
		if len(videos) != 0 {
			if err := queries.DeleteScanFiles(ctx, videos); err != nil {
				return err
			}
		}
		for _, id := range sidecars {
			if err := queries.DeleteScanSidecar(ctx, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return videos, sidecarPaths, nil
}

func (l *Library) reportSeasonRemoval(ctx context.Context, seriesID int32, attempted []string, failures scanIssues) error {
	if len(attempted) == 0 {
		return nil
	}
	scope := (refreshTitleID{kind: MediaSeries, id: seriesID}).scope()
	previous, err := l.taskStore.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	for _, issue := range previous {
		if issue.Source == removeSeasonIssueSource && issue.Scope == scope {
			if _, tried := slices.BinarySearch(attempted, issue.Subject); !tried {
				failures[issue.Subject] = issue.Issue
			}
		}
	}
	return l.removeSeasonReporter.Reconcile(ctx, scope, failures.ordered())
}
