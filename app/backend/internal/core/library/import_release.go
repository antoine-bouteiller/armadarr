package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// BeginImport stages under the root that owns this exact catalog title path.
func (l *Library) BeginImport(ctx context.Context, kind MediaKind, titlePath string) (*Publication, error) {
	root, name, err := l.store.rootForTitle(ctx, kind, titlePath)
	if err != nil {
		return nil, err
	}
	return l.BeginPublication(ctx, root.ID, name)
}

// importPath accepts exactly the file locations the next scan would inventory.
func (registered RootFolder) importPath(title, path string) (string, error) {
	rel, err := filepath.Rel(title, path)
	if err != nil {
		return "", err
	}
	dir, name := filepath.Dir(rel), filepath.Base(rel)
	if filepath.Dir(title) != registered.Path || !filepath.IsLocal(rel) || filepath.Clean(path) != path || !directName(name) || ignoredScanName(name) || dir != "." && (registered.Kind != MediaSeries || !directName(dir) || ignoredScanName(dir) || plexExtras(dir)) {
		return "", fmt.Errorf("outside scan inventory: %q", path)
	}
	return filepath.Join(filepath.Base(title), rel), nil
}

// ImportBackups captures the identities of the catalogued files an upgrade may retire.
// The journal rechecks these identities before and after moving each file. Shared
// media and its subtitles are never passed here by the importer.
func (p *Publication) ImportBackups(title string, old *MediaFile) ([]PublicationBackup, error) {
	if old == nil {
		return nil, nil
	}
	root, err := openScanRoot(p.registered.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return p.registered.inspectRelease(root, title, old)
}

func (registered RootFolder) inspectRelease(root *os.Root, title string, old *MediaFile) ([]PublicationBackup, error) {
	if !isScanVideo(old.Path) {
		return nil, fmt.Errorf("not a library video: %q", old.Path)
	}
	var backups []PublicationBackup
	add := func(path string, matches func(FileIdentity) bool) error {
		rel, err := registered.importPath(title, path)
		if err != nil {
			return err
		}
		id, err := inspectPublicationFile(root, rel, nil)
		if err != nil {
			return err
		}
		if !matches(id) {
			return fmt.Errorf("catalog identity changed or unknown: %q", path)
		}
		backups = append(backups, PublicationBackup{Path: rel, Identity: id})
		return nil
	}
	if err := add(old.Path, func(id FileIdentity) bool {
		return id.SizeBytes == old.SizeBytes && time.Unix(0, id.MTimeNS).Truncate(time.Microsecond).Equal(old.ModifiedAt)
	}); err != nil {
		return nil, err
	}
	for _, sub := range old.Subtitles {
		if _, ok := parseSidecar(old.Path, sub.Path); !ok {
			return nil, fmt.Errorf("subtitle is outside its video's sidecar names: %q", sub.Path)
		}
		if err := add(sub.Path, sub.MatchesIdentity); err != nil {
			return nil, err
		}
	}
	return backups, nil
}

// ImportRelease is one finished movie or episode and its subtitles. Stages are in
// video-then-subtitle order. RetireID is zero for a missing or shared old file.
type ImportRelease struct {
	MovieID, SeriesID, EpisodeID, RetireID int32
	TitlePath                              string
	File                                   MediaFile
	Stages                                 []string
	expected                               []FileIdentity
}

// PlanImport is called inside Finish's catalog lock. Reject other movie videos and
// unowned same-stem tracks rather than letting a subsequent scan claim them.
func (p *Publication) PlanImport(release *ImportRelease, backups []PublicationBackup) (PublicationPlan, error) {
	plan := PublicationPlan{Backups: backups}
	if !isScanVideo(release.File.Path) || len(release.Stages) != 1+len(release.File.Subtitles) {
		return plan, errors.New("invalid staged library release")
	}
	paths := []string{release.File.Path}
	for _, sub := range release.File.Subtitles {
		n, ok := parseSidecar(release.File.Path, sub.Path)
		if !ok || n.language != sub.Language || n.forced != sub.Forced || n.hearingImpaired != sub.HearingImpaired {
			return plan, fmt.Errorf("not a library sidecar: %q", sub.Path)
		}
		paths = append(paths, sub.Path)
	}
	for i, path := range paths {
		rel, err := p.registered.importPath(release.TitlePath, path)
		if err != nil {
			return plan, err
		}
		stage := release.Stages[i]
		if !directName(stage) {
			return plan, fmt.Errorf("not a stage filename: %q", stage)
		}
		id, err := inspectChild(p.stage, stage, nil)
		if err != nil {
			return plan, err
		}
		release.expected = append(release.expected, id)
		plan.Installs = append(plan.Installs, PublicationInstall{Stage: stage, Path: rel})
	}
	// Only neighbors of the final video could be accidentally adopted by a scan.
	// Do not inventory or open a whole series under the client gate for each episode.
	parent := filepath.Dir(release.File.Path)
	dir, err := openScanRoot(parent)
	if errors.Is(err, fs.ErrNotExist) && parent != release.TitlePath {
		return plan, nil
	} // New season directory.
	if err != nil {
		return plan, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return plan, err
	}
	stem := func(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) }
	for _, entry := range entries {
		if entry.IsDir() || ignoredScanName(entry.Name()) {
			continue
		}
		path := filepath.Join(parent, entry.Name())
		if slices.ContainsFunc(backups, func(b PublicationBackup) bool { return filepath.Join(p.registered.Path, b.Path) == path }) {
			continue
		}
		_, sidecar := parseSidecar(release.File.Path, path)
		if sidecar || isScanVideo(path) && (p.registered.Kind == MediaMovie || stem(path) == stem(release.File.Path)) {
			return plan, fmt.Errorf("library file already occupies the destination: %q", path)
		}
	}
	return plan, nil
}

// WriteImport stats the actual installed paths, not the source or a pre-install
// catalog snapshot. The caller records activity credit in this same transaction.
func (p *Publication) WriteImport(ctx context.Context, txn pgx.Tx, release *ImportRelease) error {
	root, err := openScanRoot(p.registered.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	stat := func(path string, index int) (FileIdentity, time.Time, error) {
		rel, err := p.registered.importPath(release.TitlePath, path)
		if err != nil {
			return FileIdentity{}, time.Time{}, err
		}
		id, err := inspectPublicationFile(root, rel, nil)
		if err == nil && id != release.expected[index] {
			err = fmt.Errorf("installed file changed: %q", path)
		}
		return id, time.Unix(0, id.MTimeNS).Truncate(time.Microsecond), err
	}
	file := release.File
	id, modified, err := stat(file.Path, 0)
	if err != nil {
		return err
	}
	snap, err := json.Marshal(file.Snapshot)
	if err != nil {
		return err
	}
	queries := p.library.store.queries.WithTx(txn)
	if release.RetireID != 0 {
		count, err := queries.RetireImportedFile(ctx, sqlc.RetireImportedFileParams{
			FileID: release.RetireID, MovieID: release.MovieID, SeriesID: release.SeriesID, EpisodeID: release.EpisodeID,
		})
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("replacement target changed")
		}
	}
	fileID, err := queries.InsertImportedFile(ctx, sqlc.InsertImportedFileParams{
		MovieID: release.MovieID, SeriesID: release.SeriesID, Path: file.Path, SizeBytes: id.SizeBytes, ModifiedAt: dbTimestamp(&modified),
		Quality: sqlc.Quality(file.Quality), QualityRevision: file.QualityRevision, Edition: file.Edition,
		ReleaseGroup: file.ReleaseGroup, SceneName: file.SceneName, MediaInfo: string(snap),
	})
	if err != nil {
		return err
	}
	if release.EpisodeID != 0 {
		count, err := queries.AttachImportedEpisodeFile(ctx, sqlc.AttachImportedEpisodeFileParams{
			FileID: fileID, EpisodeID: release.EpisodeID, SeriesID: release.SeriesID,
		})
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("import episode disappeared")
		}
	}
	for i, sub := range file.Subtitles {
		id, modified, err := stat(sub.Path, i+1)
		if err != nil {
			return err
		}
		err = queries.InsertImportedSubtitle(ctx, sqlc.InsertImportedSubtitleParams{
			MediaFileID: fileID, Path: sub.Path, Language: sqlc.Language(sub.Language), Forced: sub.Forced,
			HearingImpaired: sub.HearingImpaired, Origin: sqlc.SubtitleOrigin(sub.Origin), SizeBytes: id.SizeBytes,
			ModifiedAt: dbTimestamp(&modified), Device: subtitleCatalogBits(id.Device), Inode: subtitleCatalogBits(id.Inode),
		})
		if err != nil {
			return err
		}
	}
	return nil
}
