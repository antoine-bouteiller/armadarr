package library

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// ImportCopyProblems checks credited releases under the catalog lock. Problems are keyed
// by episode ID, or zero for a movie. A catalog or root outage defers the whole check.
func (l *Library) ImportCopyProblems(ctx context.Context, movieID, seriesID int32, episodes []int32, sourcePaths []string) (map[int32]error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	files := make(map[int32]*MediaFile)
	kind := MediaMovie
	var title string
	if movieID != 0 {
		movie, err := l.GetMovie(ctx, movieID)
		if err != nil {
			return nil, err
		}
		title, files[0], episodes = movie.Path, movie.File, []int32{0}
	} else {
		series, err := l.GetSeries(ctx, seriesID)
		if err != nil {
			return nil, err
		}
		kind, title = MediaSeries, series.Path
		for _, season := range series.Seasons {
			for _, episode := range season.Episodes {
				files[episode.ID] = episode.File
			}
		}
	}
	root, name, err := l.store.rootForTitle(ctx, kind, title)
	if err != nil {
		return nil, err
	}
	if err := l.checkPublication(ctx, root.ID, name); err != nil {
		return nil, err
	}
	dir, err := openScanRoot(root.Path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	sources := make(map[string][]string)
	for _, path := range sourcePaths {
		key := cleanupName(path)
		sources[key] = append(sources[key], path)
	}
	problems := make(map[int32]error)
	for _, id := range episodes {
		file := files[id]
		if file == nil {
			problems[id] = errors.New("no catalogued library copy; restore the file, run a library scan and retry cleanup")
			continue
		}
		entries, err := root.inspectRelease(dir, title, file)
		if err != nil {
			problems[id] = fmt.Errorf("cannot confirm library copy: %w", err)
			continue
		}
		for _, entry := range entries {
			path := filepath.Join(root.Path, entry.Path)
			if err := distinctDownloadEntry(path, entry.Identity, sources[cleanupName(path)]); err != nil {
				problems[id] = err
				break
			}
		}
	}
	return problems, nil
}

func cleanupName(path string) string {
	return cases.Fold().String(norm.NFC.String(filepath.Base(path)))
}

func distinctDownloadEntry(path string, identity FileIdentity, candidates []string) error {
	for _, source := range candidates {
		if source != path {
			parent, err := openScanRoot(filepath.Dir(source))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			info, err := parent.Lstat(filepath.Base(source))
			from, dirErr := parent.Stat(".")
			_ = parent.Close()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err := errors.Join(err, dirErr); err != nil {
				return err
			}
			if IdentifyFile(info) != identity {
				continue
			}
			to, err := os.Stat(filepath.Dir(path))
			if err != nil {
				return err
			}
			// Distinct directory entries may legitimately hardlink the same source inode.
			if !os.SameFile(from, to) {
				continue
			}
		}
		return fmt.Errorf("library copy is a download file: %q", path)
	}
	return nil
}
