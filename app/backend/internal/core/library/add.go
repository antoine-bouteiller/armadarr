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
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
)

// AddRequest identifies a title and, for a series, the TVDB seasons to select.
type AddRequest struct {
	Kind             MediaKind
	TMDBID           int
	RootFolderID     int32
	QualityProfileID int32
	Seasons          []int
}

// Add adds a title or selects more seasons for a series already in the catalog.
func (l *Library) Add(ctx context.Context, req AddRequest) (int32, error) {
	if req.Kind != MediaMovie && req.Kind != MediaSeries {
		return 0, fmt.Errorf("%w: unknown media kind %q", ErrInvalidArgument, req.Kind)
	}
	tmdbID, err := tmdbCatalogID(req.TMDBID)
	if err != nil {
		return 0, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ids, err := l.store.titleIDs(ctx, req.Kind, []int32{tmdbID})
	if err != nil {
		return 0, err
	}
	if id := ids[req.TMDBID]; id != 0 {
		if req.Kind == MediaSeries && len(req.Seasons) != 0 {
			if err := l.store.selectAdditionalSeasons(ctx, id, req.Seasons); err != nil {
				return 0, err
			}
		}
		return id, nil
	}
	return l.addNewTitle(ctx, req)
}

func (l *Library) addNewTitle(ctx context.Context, req AddRequest) (int32, error) {
	root, err := l.store.readRootFolderWithCount(ctx, req.RootFolderID)
	if err != nil {
		return 0, err
	}
	if root.Kind != req.Kind {
		return 0, fmt.Errorf("%w: %s root %d", ErrNotFound, req.Kind, req.RootFolderID)
	}
	exists, err := l.store.qualityProfileExists(ctx, req.Kind, req.QualityProfileID)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, fmt.Errorf("%w: %s quality profile %d", ErrNotFound, req.Kind, req.QualityProfileID)
	}
	_, defaults, err := l.store.getAddDefaults(ctx)
	if err != nil {
		return 0, err
	}
	if req.Kind == MediaMovie {
		movie, err := l.prepareMovie(ctx, req.TMDBID, "", false)
		if err != nil {
			return 0, addMetadataError(err)
		}
		defaults.Movie.QualityProfileID = req.QualityProfileID
		return l.addTitleFolder(ctx, root, addFolderName(movie.Title, movie.Year, "tmdb", movie.TMDBID), func(path string) (int32, error) {
			return l.store.insertMovie(ctx, movie, path, defaults.Movie, l.now())
		})
	}
	series, err := l.prepareSeries(ctx, req.TMDBID, 0, "", false)
	if err != nil {
		return 0, addMetadataError(err)
	}
	if _, err := series.seasonSelection(req.Seasons); err != nil {
		return 0, err
	}
	if exists, err := l.store.queries.TVDBSeriesExists(ctx, series.TVDBID); err != nil {
		return 0, err
	} else if exists {
		return 0, fmt.Errorf("%w: %w: %d", ErrFailedPrecondition, ErrTVDBIDInUse, series.TVDBID)
	}
	defaults.Series.QualityProfileID = req.QualityProfileID
	return l.addTitleFolder(ctx, root, addFolderName(series.Title, series.Year, "tvdb", series.TVDBID), func(path string) (int32, error) {
		return l.store.insertSeries(ctx, series, path, defaults.Series, req.Seasons, l.now())
	})
}

func addMetadataError(err error) error {
	var failure *MetadataError
	switch {
	case errors.As(err, &failure) && failure.Provider == "tmdb" && errors.Is(err, ErrMetadataNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, ErrNoTVDBID):
		return fmt.Errorf("%w: %w", ErrFailedPrecondition, err)
	default:
		return err
	}
}

func (l *Library) addTitleFolder(ctx context.Context, root RootFolder, name string, insert func(string) (int32, error)) (int32, error) {
	path := filepath.Join(root.Path, name)
	if !directName(name) {
		return 0, fmt.Errorf("%w: invalid title folder %q", ErrInvalidArgument, name)
	}
	existing, err := l.store.findScanTitle(ctx, root.Kind, path, 0)
	if err != nil {
		return 0, err
	}
	if existing.id != 0 {
		return 0, fmt.Errorf("%w: folder %q is already catalogued", ErrAlreadyExists, path)
	}
	dir := listRootOnDisk(root).open()
	if dir == nil {
		return 0, fmt.Errorf("%w: %q", ErrRootUnavailable, root.Path)
	}
	defer dir.Close()
	err = dir.Mkdir(name, 0o755)
	created := err == nil
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return 0, fmt.Errorf("create title folder %q: %w", path, err)
	}
	folder, err := openScanDir(dir, name)
	if err != nil {
		return 0, fmt.Errorf("open title folder %q: %w", path, err)
	}
	defer folder.Close()
	id, err := insert(path)
	if err != nil && created {
		// Roll back only the empty folder we created, never an adopted folder or its contents.
		before, statErr := folder.Stat(".")
		if after, currentErr := dir.Lstat(name); statErr == nil && currentErr == nil && os.SameFile(before, after) {
			return 0, errors.Join(err, dir.Remove(name))
		}
	}
	return id, err
}

var (
	trailingTitleYear = regexp.MustCompile(`\s*\([0-9]{4}\)$`)
	titlePunctuation  = regexp.MustCompile(`[,']+([\s\p{Z}]|$)`)
)

func addFolderName(title string, year int, provider string, id int32) string {
	title = strings.TrimSpace(title)
	if provider == "tvdb" {
		title = trailingTitleYear.ReplaceAllString(title, "")
	}
	title = strings.ReplaceAll(title, "&", "and")
	title = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || strings.ContainsRune(`<>:"/\|?*()[]{}`, r) {
			return -1
		}
		return r
	}, norm.NFD.String(title))
	title = norm.NFC.String(titlePunctuation.ReplaceAllString(title, "$1"))
	// A leading dot would hide the folder from the scan.
	title = strings.TrimSpace(strings.TrimLeftFunc(title, func(r rune) bool {
		return r == '.' || unicode.IsSpace(r)
	}))
	if year > 0 {
		title += fmt.Sprintf(" (%d)", year)
	}
	return strings.TrimSpace(fmt.Sprintf("%s {%s-%d}", title, provider, id))
}

func (s *Store) selectAdditionalSeasons(ctx context.Context, seriesID int32, requested []int) error {
	return s.withTx(ctx, func(queries *sqlc.Queries) error {
		seasons, err := queries.ListSeriesSeasons(ctx, seriesID)
		if err != nil {
			return err
		}
		numbers := make([]int32, 0, len(requested))
		for _, value := range requested {
			number, ok := catalogNumber(value)
			if !ok || !slices.ContainsFunc(seasons, func(s sqlc.ListSeriesSeasonsRow) bool { return s.SeasonNumber == number }) {
				return fmt.Errorf("%w: season %d", ErrNotFound, value)
			}
			numbers = append(numbers, number)
		}
		return queries.SetSelectedSeasons(ctx, sqlc.SetSelectedSeasonsParams{SeriesID: seriesID, SeasonNumbers: numbers, Selected: true})
	})
}
