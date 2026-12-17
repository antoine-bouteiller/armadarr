package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// SubtitleEpisode is the sole episode linked to a video, with its search metadata.
type SubtitleEpisode struct {
	Title
	TVDBID, EpisodeID, SeasonNumber, EpisodeNumber int32
	File                                           *MediaFile
}

// GetSubtitleEpisode reads only the requested video under WithSubtitleLock.
// An absent or shared link returns no file.
func (l *Library) GetSubtitleEpisode(ctx context.Context, seriesID, mediaID int32) (SubtitleEpisode, error) {
	var item SubtitleEpisode
	err := l.store.pool.QueryRow(ctx, `SELECT s.id, s.path, s.title, s.tmdb_id, s.tvdb_id, s.imdb_id, s.year,
 COALESCE(s.original_language_override, s.original_language), e.id, e.season_number, e.episode_number
 FROM episodes e JOIN series s ON s.id=e.series_id JOIN media_files f ON f.id=e.media_file_id AND f.series_id=s.id
 WHERE s.id=$1 AND e.media_file_id=$2
 AND NOT EXISTS (SELECT FROM episodes other WHERE other.media_file_id=e.media_file_id AND other.id<>e.id)`, seriesID, mediaID).
		Scan(&item.ID, &item.Path, &item.Title.Title, &item.TMDBID, &item.TVDBID, &item.IMDbID, &item.Year,
			&item.OriginalLanguage, &item.EpisodeID, &item.SeasonNumber, &item.EpisodeNumber)
	if errors.Is(err, pgx.ErrNoRows) {
		return SubtitleEpisode{}, nil
	}
	if err != nil {
		return SubtitleEpisode{}, err
	}
	files, err := readMediaFiles(ctx, l.store.queries, sqlc.ListCatalogFilesParams{FileID: &mediaID})
	item.File = files[mediaID]
	return item, err
}

// SubtitleRoot returns the registered owner of a title not fenced by the journal.
// Call under WithSubtitleLock; Finish checks its own reservation instead.
func (l *Library) SubtitleRoot(ctx context.Context, kind MediaKind, title string) (RootFolder, error) {
	root, name, err := l.store.rootForTitle(ctx, kind, title)
	if err != nil {
		return RootFolder{}, err
	}
	return root, l.checkPublication(ctx, root.ID, name)
}

// SubtitlePath checks the video and its sidecar against the same title inventory as publication.
func (root RootFolder) SubtitlePath(title, video, path string) (string, error) {
	if !isScanVideo(video) {
		return "", ErrFailedPrecondition
	}
	if _, err := root.importPath(title, video); err != nil {
		return "", fmt.Errorf("%w: %w", ErrFailedPrecondition, err)
	}
	if path != video {
		if _, ok := parseSidecar(video, path); !ok {
			return "", fmt.Errorf("%w: not a sidecar of %q", ErrFailedPrecondition, video)
		}
	}
	rel, err := root.importPath(title, path)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrFailedPrecondition, err)
	}
	return rel, nil
}

// OpenSubtitleInput pins a regular video or sidecar without following links. The caller closes it.
func (root RootFolder) OpenSubtitleInput(title, video, path string) (*os.File, FileIdentity, error) {
	rel, err := root.SubtitlePath(title, video, path)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	dir, err := openScanRoot(root.Path)
	if err != nil {
		return nil, FileIdentity{}, fmt.Errorf("%w: %w", ErrRootUnavailable, err)
	}
	defer dir.Close()
	parent, err := publicationParent(dir, rel)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	defer parent.Close()
	name := filepath.Base(rel)
	entry, err := parent.Lstat(name)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	if !entry.Mode().IsRegular() {
		return nil, FileIdentity{}, fmt.Errorf("%w: not a regular file: %q", ErrFailedPrecondition, path)
	}
	file, err := parent.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, FileIdentity{}, err
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(info, entry) {
		_ = file.Close()
		return nil, FileIdentity{}, fmt.Errorf("%w: file changed while opening %q", ErrFailedPrecondition, path)
	}
	return file, IdentifyFile(info), nil
}

// WithSubtitleLock serializes short subtitle catalog operations with scan, removal and publication.
// The callback must not start a publication or acquire the library lock again.
func (l *Library) WithSubtitleLock(ctx context.Context, action func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return action()
}
