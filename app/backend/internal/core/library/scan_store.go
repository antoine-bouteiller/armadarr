package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

type scanTitle struct {
	kind       MediaKind
	id         int32
	path       string
	seriesType SeriesType
}

func (title scanTitle) fileOwner() (movieID, seriesID *int32) {
	if title.kind == MediaMovie {
		return &title.id, nil
	}
	return nil, &title.id
}

func (s *Store) readRootFolder(ctx context.Context, id int32) (RootFolder, error) {
	row, err := s.queries.ReadRootFolder(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return RootFolder{}, fmt.Errorf("%w: root %d", ErrNotFound, id)
	}
	if err != nil {
		return RootFolder{}, fmt.Errorf("read root %d: %w", id, err)
	}
	return RootFolder{ID: row.ID, Kind: MediaKind(row.MediaKind), Path: row.Path}, nil
}

func (s *Store) findScanTitle(ctx context.Context, kind MediaKind, path string, tmdbID int32) (scanTitle, error) {
	title := scanTitle{kind: kind}
	var err error
	if kind == MediaMovie {
		var row sqlc.FindScanMovieRow
		row, err = s.queries.FindScanMovie(ctx, sqlc.FindScanMovieParams{Path: path, TmdbID: tmdbID})
		title.id, title.path = row.ID, row.Path
	} else {
		var row sqlc.FindScanSeriesRow
		row, err = s.queries.FindScanSeries(ctx, sqlc.FindScanSeriesParams{Path: path, TmdbID: tmdbID})
		title.id, title.path, title.seriesType = row.ID, row.Path, SeriesType(row.SeriesType)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return scanTitle{}, fmt.Errorf("find %s for scan: %w", kind, err)
	}
	return title, nil
}

func (s *Store) listScanTitles(ctx context.Context, root RootFolder) ([]scanTitle, error) {
	rows, err := s.queries.ListScanTitles(ctx, sqlc.ListScanTitlesParams{Kind: sqlc.MediaKind(root.Kind), RootPath: root.Path})
	if err != nil {
		return nil, fmt.Errorf("list scan titles in %q: %w", root.Path, err)
	}
	titles := make([]scanTitle, 0, len(rows))
	for _, row := range rows {
		titles = append(titles, scanTitle{kind: root.Kind, id: row.ID, path: row.Path})
	}
	return titles, nil
}

func (s *Store) qualityProfileExists(ctx context.Context, kind MediaKind, id int32) (bool, error) {
	return s.queries.QualityProfileExists(ctx, sqlc.QualityProfileExistsParams{MediaKind: sqlc.MediaKind(kind), ID: id})
}

func (s *Store) deleteTitleFiles(ctx context.Context, title scanTitle) error {
	movie, series := title.fileOwner()
	return s.queries.DeleteTitleFiles(ctx, sqlc.DeleteTitleFilesParams{MovieID: movie, SeriesID: series})
}

func moveScanTitle(ctx context.Context, queries *sqlc.Queries, title scanTitle, path string) error {
	if title.kind == MediaMovie {
		return queries.MoveScannedMovie(ctx, sqlc.MoveScannedMovieParams{ID: title.id, Path: path})
	}
	return queries.MoveScannedSeries(ctx, sqlc.MoveScannedSeriesParams{ID: title.id, Path: path})
}

func (s *Store) reconcileScanFiles(ctx context.Context, title scanTitle, path string, inventory []scanFile, initial bool, now time.Time, issues scanIssues) ([]scanProbe, error) {
	var probes []scanProbe
	err := s.withTx(ctx, func(queries *sqlc.Queries) error {
		if title.path != path {
			if err := moveScanTitle(ctx, queries, title, path); err != nil {
				return err
			}
		}
		movie, series := title.fileOwner()
		rows, err := queries.ListScanFiles(ctx, sqlc.ListScanFilesParams{MovieID: movie, SeriesID: series})
		if err != nil {
			return err
		}
		current := make(map[string]catalogScanFile, len(rows))
		for _, row := range rows {
			current[row.Path] = catalogScanFile{row.ID, row.Path, row.SizeBytes, row.ModifiedAt.Time, row.Probed}
		}
		var episodes []scanEpisode
		if series != nil {
			episodes, err = listScanEpisodes(ctx, queries, *series)
			if err != nil {
				return err
			}
		}
		plan := planScanVideos(title, path, inventory, current, episodes, issues)
		var deleted []int32
		for _, file := range current {
			if !plan.keep[file.id] {
				deleted = append(deleted, file.id)
				delete(current, file.path)
			}
		}
		if len(deleted) != 0 {
			if err := queries.DeleteScanFiles(ctx, deleted); err != nil {
				return err
			}
		}
		for _, video := range plan.add {
			file := video.file
			modified := file.modifiedAt()
			revision, ok := catalogNumber(max(1, video.quality.Version))
			if !ok {
				return fmt.Errorf("invalid quality revision: %d", video.quality.Version)
			}
			id, err := queries.InsertScanFile(ctx, sqlc.InsertScanFileParams{
				MovieID: movie, SeriesID: series, Path: file.path, SizeBytes: file.info.Size(), ModifiedAt: dbTimestamp(&modified),
				Quality: sqlc.Quality(cmp.Or(video.quality.Name, "Unknown")), QualityRevision: revision,
				ReleaseGroup: optionalString(video.group), Edition: optionalString(video.edition), AddedAt: dbTimestamp(&now),
			})
			if err != nil {
				return err
			}
			if len(video.episodeIDs) != 0 {
				if err := queries.AttachScanFile(ctx, sqlc.AttachScanFileParams{MediaFileID: &id, EpisodeIds: video.episodeIDs}); err != nil {
					return err
				}
			}
			current[file.path] = catalogScanFile{id: id, path: file.path, size: file.info.Size(), modified: modified}
		}
		if initial && series != nil {
			if err := queries.SelectScannedSeasons(ctx, *series); err != nil {
				return err
			}
		}
		// Only a first, video-only inventory rules out both stored and new sidecars.
		if len(rows) != 0 || len(inventory) != len(current) {
			if err := reconcileScanSidecars(ctx, queries, title, inventory, current, plan.freezeSidecars, now, issues); err != nil {
				return err
			}
		}
		for _, file := range inventory {
			if row, ok := current[file.path]; ok && !row.probed && row.matches(file) {
				probes = append(probes, scanProbe{id: row.id, file: file})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reconcile files for %q: %w", path, err)
	}
	return probes, nil
}

func listScanEpisodes(ctx context.Context, queries *sqlc.Queries, id int32) ([]scanEpisode, error) {
	rows, err := queries.ListScanEpisodes(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]scanEpisode, 0, len(rows))
	for _, row := range rows {
		episode := parser.CatalogEpisode{ID: row.ID, Season: int(row.SeasonNumber), Number: int(row.EpisodeNumber), AiredAt: nullableTime(row.AiredAt.Time, row.AiredAt.Valid)}
		if row.AbsoluteNumber != nil {
			episode.Absolute = int(*row.AbsoluteNumber)
		}
		result = append(result, scanEpisode{episode, row.MediaFileID})
	}
	return result, nil
}

func reconcileScanSidecars(ctx context.Context, queries *sqlc.Queries, title scanTitle, inventory []scanFile, videos map[string]catalogScanFile, frozen map[int32]bool, now time.Time, issues scanIssues) error {
	movie, series := title.fileOwner()
	rows, err := queries.ListScanSidecars(ctx, sqlc.ListScanSidecarsParams{MovieID: movie, SeriesID: series})
	if err != nil {
		return err
	}
	present := make(map[string]scanFile, len(inventory))
	videoDirs := make(map[string][]catalogScanFile)
	for _, file := range inventory {
		present[file.path] = file
		if video, ok := videos[file.path]; ok {
			dir := filepath.Dir(file.path)
			videoDirs[dir] = append(videoDirs[dir], video)
		}
	}
	accounted := make(map[string]bool, len(rows))
	for _, row := range rows {
		accounted[row.Path] = true
		if frozen[row.MediaFileID] {
			continue
		}
		file, ok := present[row.Path]
		if !ok {
			if err := queries.DeleteScanSidecar(ctx, row.ID); err != nil {
				return err
			}
			continue
		}
		stored := SubtitleFile{
			SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt.Time,
			Device: subtitleIdentityBits(row.Device), Inode: subtitleIdentityBits(row.Inode),
		}
		observed := IdentifyFile(file.info)
		if !stored.MatchesIdentity(observed) {
			modified := subtitleCatalogModifiedAt(observed)
			if err := queries.UpdateScanSidecarStat(ctx, sqlc.UpdateScanSidecarStatParams{
				ID: row.ID, SizeBytes: observed.SizeBytes, ModifiedAt: dbTimestamp(&modified),
				Device: subtitleCatalogBits(observed.Device), Inode: subtitleCatalogBits(observed.Inode),
			}); err != nil {
				return err
			}
		}
	}
	for _, file := range inventory {
		if isScanVideo(file.path) || accounted[file.path] {
			continue
		}
		video, sidecar, ok := matchScanSidecar(file.path, videoDirs[filepath.Dir(file.path)])
		if ok {
			ok, err = queries.SupportedLanguage(ctx, sidecar.language)
			if err != nil {
				return err
			}
		}
		if !ok {
			issues.set(file.path, "unexpected_file", map[string]string{"location": "title"})
			continue
		}
		if frozen[video.id] {
			continue
		}
		observed := IdentifyFile(file.info)
		modified := subtitleCatalogModifiedAt(observed)
		if err := queries.InsertScanSidecar(ctx, sqlc.InsertScanSidecarParams{
			MediaFileID: video.id, Path: file.path, Language: sqlc.Language(sidecar.language), Forced: sidecar.forced,
			HearingImpaired: sidecar.hearingImpaired, SizeBytes: observed.SizeBytes, ModifiedAt: dbTimestamp(&modified), AddedAt: dbTimestamp(&now),
			Device: subtitleCatalogBits(observed.Device), Inode: subtitleCatalogBits(observed.Inode),
		}); err != nil {
			return err
		}
	}
	return nil
}

// Videos arrive in path order. If stems overlap, prefer the most specific valid match.
func matchScanSidecar(path string, videos []catalogScanFile) (catalogScanFile, subtitleName, bool) {
	var video catalogScanFile
	var name subtitleName
	var length int
	for _, candidate := range videos {
		stem := len(candidate.path) - len(filepath.Ext(candidate.path))
		if parsed, ok := parseSidecar(candidate.path, path); ok && stem > length {
			video, name, length = candidate, parsed, stem
		}
	}
	return video, name, length > 0
}

func (s *Store) scanProbePending(ctx context.Context, target scanProbe) (bool, error) {
	modified := target.file.modifiedAt()
	return s.queries.ScanProbePending(ctx, sqlc.ScanProbePendingParams{ID: target.id, Path: target.file.path, SizeBytes: target.file.info.Size(), ModifiedAt: dbTimestamp(&modified)})
}

func (s *Store) saveScanProbe(ctx context.Context, target scanProbe, value string) error {
	modified := target.file.modifiedAt()
	return s.queries.SaveScanProbe(ctx, sqlc.SaveScanProbeParams{MediaInfo: &value, ID: target.id, Path: target.file.path, SizeBytes: target.file.info.Size(), ModifiedAt: dbTimestamp(&modified)})
}

func (s *Store) moveScanTitleOnly(ctx context.Context, title scanTitle, path string) error {
	return moveScanTitle(ctx, s.queries, title, path)
}
