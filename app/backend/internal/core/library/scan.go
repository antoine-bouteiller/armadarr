package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

const (
	scanTaskName            = "library.scan"
	scanSchedule            = "0 3,15 * * *"
	removeSeasonIssueSource = "library.remove_season"
)

// Prober reads a normalized snapshot from a local video file.
type Prober interface {
	Probe(context.Context, *os.File) (ffprobe.Snapshot, error)
}

// MatchFolderRequest names one direct child of a registered root, its TMDB title and profile.
type MatchFolderRequest struct {
	RootFolderID     int32
	FolderName       string
	TMDBID           int
	QualityProfileID int32
}

const (
	reasonRootFolderUnreadable tasks.IssueReason = "root_folder_unreadable"
	reasonRootFolderEmpty      tasks.IssueReason = "root_folder_empty"
	reasonTVDBIDDuplicate      tasks.IssueReason = "tvdb_id_duplicate"
)

var (
	errNoScanProfile    = errors.New("no quality profile for the media kind")
	errRootMountChanged = errors.New("registered mount identity changed")
)

type scanIssues map[string]tasks.Issue

func (issues scanIssues) set(path string, reason tasks.IssueReason, params map[string]string) {
	issues[path] = tasks.Issue{Subject: path, Reason: reason, Params: params}
}

func (issues scanIssues) ordered() []tasks.Issue {
	result := make([]tasks.Issue, 0, len(issues))
	for _, issue := range issues {
		result = append(result, issue)
	}
	slices.SortFunc(result, func(a, b tasks.Issue) int { return strings.Compare(a.Subject, b.Subject) })
	return result
}

func scanRootScope(id int32) string   { return strconv.FormatInt(int64(id), 10) }
func scanTitlesScope(id int32) string { return scanRootScope(id) + "/titles" }

type scanRootListing struct {
	root     RootFolder
	info     fs.FileInfo // nil unless available at listing time
	err      error
	entries  map[string]fs.DirEntry
	issues   scanIssues
	reserved map[string]bool // titles skipped under the catalog lock; preserve their issues
}

func listRootOnDisk(root RootFolder) *scanRootListing {
	listing := &scanRootListing{root: root, issues: scanIssues{}}
	dir, err := openScanRoot(root.Path)
	if err != nil {
		listing.err = err
		return listing
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		listing.err = err
		return listing
	}
	byName := make(map[string]fs.DirEntry, len(entries))
	for _, entry := range entries {
		if !ignoredScanName(entry.Name()) {
			byName[entry.Name()] = entry
		}
	}
	if len(byName) == 0 && root.TitleCount != 0 {
		return listing
	}
	info, err := dir.Stat(".")
	if err == nil {
		listing.info, listing.entries = info, byName
	}
	listing.err = err
	return listing
}

func (listing *scanRootListing) open() *os.Root {
	dir, _ := listing.openChecked()
	return dir
}

func (listing *scanRootListing) openChecked() (*os.Root, error) {
	if listing.info == nil {
		return nil, listing.err
	}
	dir, err := openScanRoot(listing.root.Path)
	if err != nil {
		return nil, err
	}
	info, err := dir.Stat(".")
	if err != nil {
		_ = dir.Close()
		return nil, err
	}
	if !os.SameFile(listing.info, info) {
		_ = dir.Close()
		return nil, errRootMountChanged
	}
	// If the directory changed, an originally available root may now look unmounted.
	// Don't reuse its negative observations or reconcile away its previous issues.
	if !info.ModTime().Equal(listing.info.ModTime()) && len(listing.entries) != 0 {
		entries, err := fs.ReadDir(dir.FS(), ".")
		if err != nil || !slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return !ignoredScanName(entry.Name()) }) {
			_ = dir.Close()
			return nil, err
		}
	}
	return dir, nil
}

func (listing *scanRootListing) hasTitle(name string, original fs.FileInfo) bool {
	dir := listing.open()
	if dir == nil {
		return false
	}
	defer dir.Close()
	current, err := dir.Lstat(name)
	return err == nil && current.IsDir() && os.SameFile(original, current)
}

func mayBeTitleFolder(entry fs.DirEntry) bool {
	return entry.IsDir() || entry.Type()&os.ModeSymlink != 0
}

// A negative observation requires both the original available listing and a live check.
func (listing *scanRootListing) confirmsAbsent(name string) bool {
	if !directName(name) || ignoredScanName(name) || len(listing.entries) == 0 {
		return false
	}
	if entry := listing.entries[name]; entry != nil && mayBeTitleFolder(entry) {
		return false
	}
	dir := listing.open()
	if dir == nil {
		return false
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	return errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0)
}

func (l *Library) rootStillRegistered(ctx context.Context, root RootFolder) (bool, error) {
	current, err := l.store.readRootFolder(ctx, root.ID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil && current.Kind == root.Kind && current.Path == root.Path, err
}

func (l *Library) scan(ctx context.Context, report *tasks.Report) error {
	roots, err := l.listScanRoots(ctx)
	if err != nil {
		return err
	}
	return l.scanListedRoots(ctx, report, roots)
}

func (l *Library) listScanRoots(ctx context.Context) ([]*scanRootListing, error) {
	roots, err := l.store.listRootFolders(ctx)
	if err != nil {
		return nil, err
	}
	listings := make([]*scanRootListing, 0, len(roots))
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		listing, err := l.listRegisteredRoot(ctx, root)
		if err != nil {
			return nil, err
		}
		if listing != nil {
			listings = append(listings, listing)
		}
	}
	return listings, nil
}

func (l *Library) listRegisteredRoot(ctx context.Context, root RootFolder) (*scanRootListing, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	registered, err := l.rootStillRegistered(ctx, root)
	if err != nil || !registered {
		return nil, err
	}
	listing := listRootOnDisk(root)
	if listing.info != nil {
		matches, err := l.matchesPublicationMount(ctx, root.ID, IdentifyFile(listing.info))
		if err != nil {
			return nil, err
		}
		if !matches {
			listing.info, listing.entries, listing.err = nil, nil, errRootMountChanged
		}
	}
	return listing, nil
}

type scanCandidate struct {
	root *scanRootListing
	name string
	path string
}

func (l *Library) scanListedRoots(ctx context.Context, report *tasks.Report, roots []*scanRootListing) error {
	if len(roots) == 0 {
		return nil
	}
	previous, err := l.taskStore.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	prior := make(map[string][]tasks.StoredIssue)
	removal := make(map[string]bool)
	for _, issue := range previous {
		switch issue.Source {
		case scanTaskName:
			prior[issue.Scope] = append(prior[issue.Scope], issue)
		case removeSeasonIssueSource:
			removal[issue.Scope] = true
		}
	}
	byPath := indexScanRoots(roots)
	var candidates []scanCandidate
	for _, root := range roots {
		for name, entry := range root.entries {
			path := filepath.Join(root.root.Path, name)
			if mayBeTitleFolder(entry) {
				candidates = append(candidates, scanCandidate{root: root, name: name, path: path})
			} else {
				root.issues.set(path, "unexpected_file", map[string]string{"location": "root"})
			}
		}
	}
	slices.SortFunc(candidates, func(a, b scanCandidate) int { return strings.Compare(a.path, b.path) })
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		probes, err := l.scanCandidate(ctx, candidate, byPath, prior[scanTitlesScope(candidate.root.root.ID)], removal)
		if err != nil {
			return err
		}
		if err := l.probeScannedFiles(ctx, candidate.root, probes, candidate.root.issues); err != nil {
			return err
		}
	}
	for _, root := range roots {
		if root.info != nil {
			if err := l.scanMissingTitles(ctx, root, removal); err != nil {
				return err
			}
		}
		if err := l.finishScanRoot(ctx, report, root); err != nil {
			return err
		}
	}
	return nil
}

func indexScanRoots(roots []*scanRootListing) map[string]*scanRootListing {
	result := make(map[string]*scanRootListing, len(roots))
	for _, root := range roots {
		result[root.root.Path] = root
	}
	return result
}

func (l *Library) scanCandidate(ctx context.Context, candidate scanCandidate, roots map[string]*scanRootListing, previous []tasks.StoredIssue, removals map[string]bool) ([]scanProbe, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root := candidate.root
	registered, err := l.rootStillRegistered(ctx, root.root)
	if err != nil || !registered {
		return nil, err
	}
	dir := root.open()
	if dir == nil {
		return nil, nil
	}
	defer dir.Close()
	_, probes, err := l.reconcileScanFolder(ctx, dir, candidate, roots, nil, previous, removals)
	return probes, err
}

// MatchFolder attaches an existing folder to a TMDB title without creating or renaming files.
func (l *Library) MatchFolder(ctx context.Context, req MatchFolderRequest) (int32, error) {
	if !directName(req.FolderName) || ignoredScanName(req.FolderName) {
		return 0, fmt.Errorf("%w: expected a direct folder name", ErrInvalidArgument)
	}
	if _, err := tmdbCatalogID(req.TMDBID); err != nil {
		return 0, err
	}
	id, root, probes, err := l.matchScanFolder(ctx, req)
	if err != nil {
		return 0, err
	}
	// The job owns scan issue scopes, and will retry any failed probe.
	err = l.probeScannedFiles(ctx, root, probes, scanIssues{})
	if l.scanJob != nil {
		l.scanJob.Request()
	}
	return id, err
}

func (l *Library) matchScanFolder(ctx context.Context, req MatchFolderRequest) (int32, *scanRootListing, []scanProbe, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	roots, err := l.store.listRootFolders(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	var target *scanRootListing
	for _, root := range roots {
		if req.RootFolderID == root.ID {
			target = listRootOnDisk(root)
			break
		}
	}
	if target == nil {
		return 0, nil, nil, fmt.Errorf("%w: root %d", ErrNotFound, req.RootFolderID)
	}
	dir := target.open()
	if dir == nil {
		return 0, nil, nil, fmt.Errorf("%w: folder %q unavailable", ErrNotFound, req.FolderName)
	}
	defer dir.Close()
	candidate := scanCandidate{root: target, name: req.FolderName, path: filepath.Join(target.root.Path, req.FolderName)}
	id, probes, err := l.reconcileScanFolder(ctx, dir, candidate, map[string]*scanRootListing{target.root.Path: target}, &req, nil, nil)
	return id, target, probes, err
}

// reconcileScanFolder runs under the catalog lock. No result from the root listing substitutes
// for inspecting the current folder, including after a metadata request.
func (l *Library) reconcileScanFolder(ctx context.Context, dir *os.Root, candidate scanCandidate, roots map[string]*scanRootListing, match *MatchFolderRequest, previous []tasks.StoredIssue, removals map[string]bool) (int32, []scanProbe, error) {
	kind, issues := candidate.root.root.Kind, candidate.root.issues
	path, name := candidate.path, candidate.name
	reserved, err := l.skipPublicationTitle(ctx, candidate.root, name)
	if reserved && match != nil {
		return 0, nil, fmt.Errorf("%w: publication pending for %q", ErrFailedPrecondition, path)
	}
	if err != nil || reserved {
		return 0, nil, err
	}
	folder, err := dir.Lstat(name)
	if err != nil || !folder.IsDir() {
		if match != nil {
			return 0, nil, fmt.Errorf("%w: folder %q", ErrNotFound, path)
		}
		markScanUnreadable(issues, path, previous)
		return 0, nil, nil
	}
	title, err := l.store.findScanTitle(ctx, kind, path, 0)
	if err != nil {
		return 0, nil, err
	}
	if match != nil && title.id != 0 {
		return 0, nil, fmt.Errorf("%w: folder %q is already catalogued", ErrAlreadyExists, path)
	}
	var tmdbID, tvdbID int32
	if title.id == 0 {
		if match != nil {
			tmdbID, err = tmdbCatalogID(match.TMDBID)
		} else {
			tmdbID, tvdbID, err = l.scanFolderIDs(ctx, kind, name)
		}
		if err != nil {
			return 0, nil, scanFolderError(issues, path, match, err)
		}
		title, err = l.store.findScanTitle(ctx, kind, path, tmdbID)
		if err != nil {
			return 0, nil, err
		}
	}
	if match != nil {
		exists, err := l.store.qualityProfileExists(ctx, kind, match.QualityProfileID)
		if err != nil {
			return 0, nil, err
		}
		if !exists {
			return 0, nil, fmt.Errorf("%w: %s quality profile %d", ErrNotFound, kind, match.QualityProfileID)
		}
	}
	initial := title.id == 0
	var oldRoot *scanRootListing
	if !initial && title.path != path {
		oldPath := filepath.Dir(title.path)
		oldRoot = roots[oldPath]
		if match != nil && oldRoot == nil {
			oldRoot, err = l.listMatchPreviousRoot(ctx, oldPath, kind)
			if err != nil {
				return 0, nil, err
			}
		}
		canMove, err := l.scanCanMove(ctx, title, oldRoot)
		if err != nil {
			return 0, nil, err
		}
		if !canMove {
			return 0, nil, scanFolderError(issues, path, match, fmt.Errorf("%w: title's previous folder is not confirmed absent", ErrAlreadyExists))
		}
	}

	var addition scanAddition
	if initial {
		addition, err = l.prepareScanAddition(ctx, candidate.root.root, tmdbID, tvdbID, match)
		if err != nil {
			return 0, nil, scanFolderError(issues, path, match, err)
		}
	}
	inventory, inventoryErr := inspectTitleInventory(dir, name, kind, folder)
	// Do not publish inventory from a folder replaced during inspection or metadata lookup.
	if !candidate.root.hasTitle(name, folder) {
		if match != nil {
			return 0, nil, fmt.Errorf("%w: folder %q changed during inspection", ErrNotFound, path)
		}
		markScanUnreadable(issues, path, previous)
		return 0, nil, nil
	}
	if oldRoot != nil {
		canMove, moveErr := l.scanCanMove(ctx, title, oldRoot)
		if moveErr != nil {
			return 0, nil, moveErr
		}
		if !canMove {
			return 0, nil, scanFolderError(issues, path, match, fmt.Errorf("%w: title's previous folder is not confirmed absent", ErrAlreadyExists))
		}
	}
	if initial {
		title, err = l.insertScanAddition(ctx, kind, path, addition)
		if err != nil {
			return 0, nil, scanFolderError(issues, path, match, err)
		}
	}
	if inventoryErr != nil {
		if oldRoot != nil {
			// Keep the moved title's old associations until the new path has a complete read.
			if err := l.store.moveScanTitleOnly(ctx, title, path); err != nil {
				return 0, nil, err
			}
		}
		markScanUnreadable(issues, path, previous)
		return title.id, nil, nil
	}
	probes, err := l.store.reconcileScanFiles(ctx, title, path, inventory, initial, l.now(), issues)
	if err != nil {
		return 0, nil, err
	}
	if oldRoot != nil {
		if err := l.clearAbsentRemovalIssues(ctx, nil, title, title.path, removals); err != nil {
			return 0, nil, err
		}
	}
	if err := l.clearAbsentRemovalIssues(ctx, dir, title, path, removals); err != nil {
		return 0, nil, err
	}
	return title.id, probes, nil
}

func markScanUnreadable(issues scanIssues, path string, previous []tasks.StoredIssue) {
	for _, issue := range previous {
		if pathBelow(path, issue.Subject) {
			issues[issue.Subject] = issue.Issue
		}
	}
	issues.set(path, "folder_unreadable", nil)
}

// Manual matching has no job listing. Read only the other root whose absence matters.
func (l *Library) listMatchPreviousRoot(ctx context.Context, path string, kind MediaKind) (*scanRootListing, error) {
	roots, err := l.store.listRootFolders(ctx)
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		if root.Path == path && root.Kind == kind {
			return listRootOnDisk(root), nil
		}
	}
	return nil, nil
}

func (l *Library) scanCanMove(ctx context.Context, title scanTitle, old *scanRootListing) (bool, error) {
	if old == nil || old.root.Kind != title.kind {
		return false, nil
	}
	reserved, err := l.skipPublicationTitle(ctx, old, filepath.Base(title.path))
	if err != nil || reserved {
		return false, err
	}
	registered, err := l.rootStillRegistered(ctx, old.root)
	return registered && old.confirmsAbsent(filepath.Base(title.path)), err
}

func (l *Library) scanMissingTitles(ctx context.Context, root *scanRootListing, removals map[string]bool) error {
	titles, err := l.store.listScanTitles(ctx, root.root)
	if err != nil {
		return err
	}
	for _, title := range titles {
		if entry := root.entries[filepath.Base(title.path)]; entry != nil && mayBeTitleFolder(entry) {
			continue
		}
		if err := l.scanMissingTitle(ctx, root, title, removals); err != nil {
			return err
		}
	}
	return nil
}

func (l *Library) scanMissingTitle(ctx context.Context, root *scanRootListing, title scanTitle, removals map[string]bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	registered, err := l.rootStillRegistered(ctx, root.root)
	if err != nil || !registered || !root.confirmsAbsent(filepath.Base(title.path)) {
		return err
	}
	reserved, err := l.skipPublicationTitle(ctx, root, filepath.Base(title.path))
	if err != nil || reserved {
		return err
	}
	current, err := l.store.findScanTitle(ctx, title.kind, title.path, 0)
	if err != nil || current.id != title.id {
		return err
	}
	if err := l.store.deleteTitleFiles(ctx, title); err != nil {
		return err
	}
	root.issues.set(title.path, "title_folder_missing", nil)
	return l.clearAbsentRemovalIssues(ctx, nil, title, title.path, removals)
}

func (l *Library) finishScanRoot(ctx context.Context, report *tasks.Report, root *scanRootListing) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	registered, err := l.rootStillRegistered(ctx, root.root)
	if err != nil || !registered {
		return err
	}
	scope := scanRootScope(root.root.ID)
	dir, openErr := root.openChecked()
	if dir == nil {
		issue := tasks.Issue{Subject: root.root.Path, Reason: reasonRootFolderEmpty}
		if openErr != nil {
			issue = unreadableRootIssue(root.root.Path, openErr)
		}
		return report.Reconcile(ctx, scope, []tasks.Issue{issue})
	}
	_ = dir.Close()
	if err := report.Reconcile(ctx, scope, nil); err != nil {
		return err
	}
	if len(root.reserved) != 0 {
		previous, err := l.taskStore.ListIssues(ctx, true)
		if err != nil {
			return err
		}
		for _, issue := range previous {
			if issue.Source == scanTaskName && issue.Scope == scanTitlesScope(root.root.ID) && root.reserved[publicationTitle(root.root.Path, issue.Subject)] {
				root.issues[issue.Subject] = issue.Issue
			}
		}
	}
	return report.Reconcile(ctx, scanTitlesScope(root.root.ID), root.issues.ordered())
}

// Folder tokens are counted before resolution: neither provider precedence nor a second token
// with the same ID can make a multi-token folder unambiguous.
var scanFolderToken = regexp.MustCompile(`(?i)\{((?:tmdb|tvdb)(?:id)?-[0-9]+|imdb(?:id)?-tt[0-9]+)\}|\[((?:tmdb|tvdb)(?:id)?-[0-9]+|imdb(?:id)?-tt[0-9]+)\]`)

func (l *Library) scanFolderIDs(ctx context.Context, kind MediaKind, name string) (tmdbID, tvdbID int32, err error) {
	matches := scanFolderToken.FindAllStringSubmatch(name, 2)
	if len(matches) != 1 {
		return 0, 0, ErrMetadataNotFound
	}
	token := matches[0][1] + matches[0][2]
	provider, value, _ := strings.Cut(strings.ToLower(token), "-")
	source := ExternalIMDb
	if !strings.HasPrefix(provider, "imdb") {
		id, err := strconv.ParseInt(value, 10, 32)
		if err != nil || id == 0 {
			return 0, 0, ErrMetadataNotFound
		}
		if strings.HasPrefix(provider, "tmdb") {
			return int32(id), 0, nil
		}
		source, tvdbID = ExternalTVDB, int32(id)
	}
	found, err := l.metadata.Find(ctx, kind, source, value)
	if err != nil {
		return 0, 0, providerError("tmdb", err)
	}
	if len(found) != 1 {
		return 0, 0, ErrMetadataNotFound
	}
	tmdbID, err = tmdbCatalogID(found[0])
	if err != nil {
		return 0, 0, ErrMetadataNotFound
	}
	return tmdbID, tvdbID, nil
}

type scanAddition struct {
	defaults AddDefaults
	movie    preparedMovie
	series   preparedSeries
}

func (l *Library) prepareScanAddition(ctx context.Context, root RootFolder, tmdbID, tvdbID int32, match *MatchFolderRequest) (scanAddition, error) {
	_, defaults, err := l.store.getAddDefaults(ctx)
	if err != nil {
		return scanAddition{}, err
	}
	if root.Kind == MediaMovie {
		defaults.Movie.RootFolderID = root.ID
	} else {
		defaults.Series.RootFolderID = root.ID
	}
	if match != nil {
		if root.Kind == MediaMovie {
			defaults.Movie.QualityProfileID = match.QualityProfileID
		} else {
			defaults.Series.QualityProfileID = match.QualityProfileID
		}
	}
	addition := scanAddition{defaults: defaults}
	if root.Kind == MediaMovie {
		if defaults.Movie.QualityProfileID == 0 {
			return scanAddition{}, errNoScanProfile
		}
		addition.movie, err = l.prepareMovie(ctx, int(tmdbID), "", false)
	} else {
		if defaults.Series.QualityProfileID == 0 {
			return scanAddition{}, errNoScanProfile
		}
		addition.series, err = l.prepareSeries(ctx, int(tmdbID), int(tvdbID), "", false)
	}
	return addition, err
}

func (l *Library) insertScanAddition(ctx context.Context, kind MediaKind, path string, addition scanAddition) (scanTitle, error) {
	title := scanTitle{kind: kind, path: path, seriesType: addition.series.SeriesType}
	var err error
	if kind == MediaMovie {
		title.id, err = l.store.insertMovie(ctx, addition.movie, path, addition.defaults.Movie, l.now())
	} else {
		title.id, err = l.store.insertSeries(ctx, addition.series, path, addition.defaults.Series, nil, l.now())
	}
	return title, err
}

func unreadableRootIssue(path string, err error) tasks.Issue {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	if errors.Is(err, errRootMountChanged) {
		err = errRootMountChanged
	}
	return tasks.Issue{Subject: path, Reason: reasonRootFolderUnreadable, Params: map[string]string{"error": err.Error()}}
}

func scanFolderError(issues scanIssues, path string, match *MatchFolderRequest, err error) error {
	if match != nil {
		return err
	}
	var provider *MetadataError
	var tvdbConflict tvdbIDInUseError
	switch {
	case errors.As(err, &tvdbConflict):
		issues.set(path, reasonTVDBIDDuplicate, map[string]string{"tvdbId": strconv.FormatInt(int64(tvdbConflict.id), 10)})
	case errors.Is(err, ErrAlreadyExists), errors.Is(err, ErrTVDBIDInUse):
		issues.set(path, "duplicate", nil)
	case errors.Is(err, errNoScanProfile):
		issues.set(path, "no_quality_profile", nil)
	case errors.As(err, &provider) && provider.IssueReason() != "tmdb_not_found":
		issues.set(path, provider.IssueReason(), provider.issueParams())
	case errors.Is(err, ErrMetadataNotFound):
		issues.set(path, "unmatched_folder", nil)
	default:
		return err
	}
	return nil
}
