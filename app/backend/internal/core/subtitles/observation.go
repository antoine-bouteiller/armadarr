package subtitles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

var errStale = fmt.Errorf("%w: subtitle inputs changed", library.ErrFailedPrecondition)

type observation struct {
	titleState
	video
	root     library.RootFolder
	identity library.FileIdentity
}

func (observed observation) open(path string) (*os.File, library.FileIdentity, error) {
	file, identity, err := observed.root.OpenSubtitleInput(observed.title.Path, observed.file.Path, path)
	if err != nil {
		return nil, identity, errors.Join(errStale, err)
	}
	return file, identity, nil
}

func (s *Service) owner(ctx context.Context, mediaID, subtitleID int32) (titleID, int32, error) {
	var owner titleID
	if mediaID <= 0 && subtitleID <= 0 {
		return owner, 0, library.ErrInvalidArgument
	}
	err := s.pool.QueryRow(ctx, `SELECT CASE WHEN movie_id IS NOT NULL THEN 'movie' ELSE 'series' END,coalesce(movie_id,series_id),id
 FROM media_files WHERE id=coalesce(nullif($1::integer,0),(SELECT media_file_id FROM subtitle_files WHERE id=$2))`, mediaID, subtitleID).Scan(&owner.Kind, &owner.ID, &mediaID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = library.ErrNotFound
	}
	return owner, mediaID, err
}

func (state titleState) find(mediaID int32) (video, bool) {
	for _, item := range state.videos {
		if item.file.ID == mediaID {
			return item, true
		}
	}
	return video{}, false
}

func (observed observation) sidecar(id int32) (library.SubtitleFile, error) {
	for _, sub := range observed.file.Subtitles {
		if sub.ID == id {
			if sub.Path == observed.file.Path {
				return sub, errStale
			}
			return sub, nil
		}
	}
	return library.SubtitleFile{}, library.ErrNotFound
}

// observe pins the video generation while the catalog is locked. Keep the descriptor for probe,
// hashing and sampling after releasing the lock.
func (s *Service) observe(ctx context.Context, state titleState, item video) (observation, *os.File, error) {
	observed := observation{titleState: state, video: item}
	root, err := s.catalog.SubtitleRoot(ctx, state.Kind, state.title.Path)
	if err != nil {
		return observed, nil, err
	}
	observed.root = root
	file, identity, err := observed.open(item.file.Path)
	if err != nil {
		return observed, nil, err
	}
	if identity.SizeBytes != item.file.SizeBytes || !time.Unix(0, identity.MTimeNS).Truncate(time.Microsecond).Equal(item.file.ModifiedAt) {
		_ = file.Close()
		return observed, nil, errStale
	}
	observed.identity = identity
	return observed, file, nil
}

func (s *Service) forSidecar(ctx context.Context, id int32) (observation, *os.File, library.SubtitleFile, error) {
	owner, mediaID, err := s.owner(ctx, 0, id)
	if err != nil {
		return observation{}, nil, library.SubtitleFile{}, err
	}
	state, err := s.readTitle(ctx, owner, mediaID)
	if err != nil {
		return observation{}, nil, library.SubtitleFile{}, err
	}
	item, ok := state.find(mediaID)
	if !ok {
		return observation{}, nil, library.SubtitleFile{}, errStale
	}
	observed, file, err := s.observe(ctx, state, item)
	if err != nil {
		return observed, nil, library.SubtitleFile{}, err
	}
	sub, err := observed.sidecar(id)
	if err != nil {
		_ = file.Close()
		return observed, nil, sub, err
	}
	return observed, file, sub, nil
}

// current runs under the library lock. Inside Finish the journal has already checked the root.
func (s *Service) current(ctx context.Context, before observation, publishing bool) (observation, error) {
	state, err := s.readTitle(ctx, before.titleID, before.file.ID)
	if err != nil {
		return observation{}, err
	}
	item, ok := state.find(before.file.ID)
	if !ok || state.title.Path != before.title.Path || state.title.OriginalLanguage != before.title.OriginalLanguage ||
		item.file.Path != before.file.Path || item.episodeID != before.episodeID || item.query != before.query ||
		!reflect.DeepEqual(item.file.Snapshot, before.file.Snapshot) {
		return observation{}, errStale
	}
	if !publishing {
		root, err := s.catalog.SubtitleRoot(ctx, state.Kind, state.title.Path)
		if err != nil {
			return observation{}, err
		}
		if root.ID != before.root.ID {
			return observation{}, errStale
		}
	}
	current := observation{titleState: state, video: item, root: before.root, identity: before.identity}
	file, identity, err := current.open(item.file.Path)
	if err != nil {
		return observation{}, err
	}
	defer file.Close()
	if identity != before.identity || item.file.SizeBytes != before.file.SizeBytes || !item.file.ModifiedAt.Equal(before.file.ModifiedAt) {
		return observation{}, errStale
	}
	return current, ctx.Err()
}

func (observed observation) confirm(sub library.SubtitleFile, expected library.FileIdentity) error {
	if !sub.MatchesIdentity(expected) {
		return errStale
	}
	file, identity, err := observed.open(sub.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	if identity != expected {
		return errStale
	}
	return nil
}
