package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

// ListMovies returns movie summaries in title order.
func (l *Library) ListMovies(ctx context.Context) ([]Movie, error) {
	return readMovies(ctx, l.store.queries, l.now(), nil, nil)
}

// GetMovie returns a movie with its catalogued file and current issues.
func (l *Library) GetMovie(ctx context.Context, id int32) (Movie, error) {
	var movie Movie
	now := l.now()
	err := l.store.readSnapshot(ctx, func(queries *sqlc.Queries) error {
		movies, err := readMovies(ctx, queries, now, &id, nil)
		if err != nil {
			return err
		}
		title := refreshTitleID{kind: MediaMovie, id: id}
		if len(movies) == 0 {
			return fmt.Errorf("%w: %s", ErrNotFound, title.scope())
		}
		movie = movies[0]
		if movie.HasFile {
			files, err := readMediaFiles(ctx, queries, sqlc.ListCatalogFilesParams{MovieID: &id})
			if err != nil {
				return err
			}
			for _, file := range files { // Movie ownership is unique.
				movie.File = file
			}
		}
		movie.Issues, err = readTitleIssues(ctx, queries, title, movie.Path)
		return err
	})
	if err != nil {
		return Movie{}, err
	}
	return movie, nil
}

func readMovies(ctx context.Context, queries *sqlc.Queries, now time.Time, id *int32, tmdbIDs []int32) ([]Movie, error) {
	rows, err := queries.ListCatalogMovies(ctx, sqlc.ListCatalogMoviesParams{TitleID: id, TmdbIds: tmdbIDs})
	if err != nil {
		return nil, fmt.Errorf("read movies: %w", err)
	}
	today := now.UTC().Truncate(24 * time.Hour)
	movies := make([]Movie, 0, len(rows))
	for _, row := range rows {
		stored := row.Movie
		movie := Movie{
			Title: Title{
				ID: stored.ID, TMDBID: stored.TmdbID, IMDbID: stored.ImdbID, Title: stored.Title, Year: stored.Year, Overview: stored.Overview,
				PosterPath: stored.PosterPath, RuntimeMinutes: stored.RuntimeMinutes, TMDBRating: stored.TmdbRating, TMDBVotes: stored.TmdbVotes,
				Path:             stored.Path,
				QualityProfileID: stored.QualityProfileID, AddedAt: stored.AddedAt.Time, RefreshedAt: nullableTime(stored.RefreshedAt.Time, stored.RefreshedAt.Valid),
			},
			MinimumAvailability: MinimumAvailability(stored.MinimumAvailability), HasFile: row.HasFile,
			InCinemasOn: nullableTime(stored.InCinemasOn.Time, stored.InCinemasOn.Valid), DigitalReleaseOn: nullableTime(stored.DigitalReleaseOn.Time, stored.DigitalReleaseOn.Valid),
			PhysicalReleaseOn: nullableTime(stored.PhysicalReleaseOn.Time, stored.PhysicalReleaseOn.Valid),
		}
		if len(row.Overviews) != 0 {
			if err := json.Unmarshal(row.Overviews, &movie.Overviews); err != nil {
				return nil, fmt.Errorf("decode movie %d overviews: %w", stored.ID, err)
			}
		}
		movie.setOriginalLanguage(stored.OriginalLanguage, stored.OriginalLanguageOverride)
		movie.MetadataLanguage = string(stored.MetadataLanguage)
		movie.Available = movie.availableOn(today)
		movie.Missing = movie.Available && !movie.HasFile
		movies = append(movies, movie)
	}
	return movies, nil
}

func (title *Title) setOriginalLanguage(tmdb sqlc.Language, override *sqlc.Language) {
	title.TMDBOriginalLanguage, title.OriginalLanguage = string(tmdb), string(tmdb)
	if override != nil {
		title.OriginalLanguageOverride, title.OriginalLanguage = string(*override), string(*override)
	}
}

func (movie Movie) availableOn(today time.Time) bool {
	if movie.MinimumAvailability == AvailabilityAnnounced {
		return true
	}
	if movie.MinimumAvailability == AvailabilityInCinemas && movie.InCinemasOn != nil && !movie.InCinemasOn.After(today) {
		return true
	}
	if released := earlierOf(movie.DigitalReleaseOn, movie.PhysicalReleaseOn); released != nil {
		return !released.After(today)
	}
	return movie.InCinemasOn != nil && !movie.InCinemasOn.AddDate(0, 0, 90).After(today)
}

// ListSeries returns series summaries in title order, with coverage over selected seasons.
func (l *Library) ListSeries(ctx context.Context) ([]Series, error) {
	return readSeries(ctx, l.store.queries, l.now(), nil, nil)
}

// GetSeries returns a series with seasons, episodes, linked files and current issues.
func (l *Library) GetSeries(ctx context.Context, id int32) (Series, error) {
	var series Series
	now := l.now()
	err := l.store.readSnapshot(ctx, func(queries *sqlc.Queries) error {
		list, err := readSeries(ctx, queries, now, &id, nil)
		if err != nil {
			return err
		}
		title := refreshTitleID{kind: MediaSeries, id: id}
		if len(list) == 0 {
			return fmt.Errorf("%w: %s", ErrNotFound, title.scope())
		}
		series = list[0]
		series.Seasons, err = readCatalogSeasons(ctx, queries, id, now)
		if err != nil {
			return err
		}
		series.Issues, err = readTitleIssues(ctx, queries, title, series.Path)
		return err
	})
	if err != nil {
		return Series{}, err
	}
	return series, nil
}

func readSeries(ctx context.Context, queries *sqlc.Queries, now time.Time, id *int32, tmdbIDs []int32) ([]Series, error) {
	rows, err := queries.ListCatalogSeries(ctx, sqlc.ListCatalogSeriesParams{TitleID: id, AsOf: dbTimestamp(&now), TmdbIds: tmdbIDs})
	if err != nil {
		return nil, fmt.Errorf("read series: %w", err)
	}
	series := make([]Series, 0, len(rows))
	for _, row := range rows {
		stored := row.Series
		availability := episodeCoverage(row.Aired, row.WithFile)
		if availability == Upcoming && SeriesStatus(stored.Status) == SeriesEnded {
			availability = Available
		}
		show := Series{
			Title: Title{
				ID: stored.ID, TMDBID: stored.TmdbID, IMDbID: stored.ImdbID, Title: stored.Title, Year: stored.Year, Overview: stored.Overview,
				PosterPath: stored.PosterPath, RuntimeMinutes: stored.RuntimeMinutes, TMDBRating: stored.TmdbRating, TMDBVotes: stored.TmdbVotes,
				Path:             stored.Path,
				QualityProfileID: stored.QualityProfileID, AddedAt: stored.AddedAt.Time, RefreshedAt: nullableTime(stored.RefreshedAt.Time, stored.RefreshedAt.Valid),
			},
			TVDBID: stored.TvdbID, Status: SeriesStatus(stored.Status), SeriesType: SeriesType(stored.SeriesType), SeasonFolder: stored.SeasonFolder,
			Availability: availability,
		}
		if len(row.Overviews) != 0 {
			if err := json.Unmarshal(row.Overviews, &show.Overviews); err != nil {
				return nil, fmt.Errorf("decode series %d overviews: %w", stored.ID, err)
			}
		}
		show.setOriginalLanguage(stored.OriginalLanguage, stored.OriginalLanguageOverride)
		show.MetadataLanguage = string(stored.MetadataLanguage)
		series = append(series, show)
	}
	return series, nil
}

func readCatalogSeasons(ctx context.Context, queries *sqlc.Queries, id int32, now time.Time) ([]Season, error) {
	rows, err := queries.ListSeriesSeasons(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read seasons of series %d: %w", id, err)
	}
	episodes, err := queries.ListCatalogEpisodes(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read episodes of series %d: %w", id, err)
	}
	files, err := readMediaFiles(ctx, queries, sqlc.ListCatalogFilesParams{SeriesID: &id})
	if err != nil {
		return nil, err
	}
	result := make([]Season, 0, len(rows))
	// Both the season and episode queries return rows in increasing season order.
	for _, row := range rows {
		season := Season{Number: row.SeasonNumber, Selected: row.Selected}
		var aired, withFile int64
		for len(episodes) > 0 && episodes[0].SeasonNumber == row.SeasonNumber {
			stored := episodes[0]
			episodes = episodes[1:]
			episode := Episode{
				ID: stored.ID, TVDBID: stored.TvdbID, Number: stored.EpisodeNumber, AbsoluteNumber: stored.AbsoluteNumber,
				Title: stored.Title, Overview: stored.Overview, RuntimeMinutes: stored.RuntimeMinutes, AiredAt: nullableTime(stored.AiredAt.Time, stored.AiredAt.Valid),
			}
			if stored.MediaFileID != nil {
				episode.File = files[*stored.MediaFileID]
			}
			if stored.AiredAt.Valid && !stored.AiredAt.Time.After(now) {
				aired++
				if episode.File != nil {
					withFile++
				} else {
					episode.Missing = row.Selected
				}
			}
			season.Episodes = append(season.Episodes, episode)
		}
		season.Availability = episodeCoverage(aired, withFile)
		result = append(result, season)
	}
	return result, nil
}

func episodeCoverage(aired, withFile int64) Availability {
	switch {
	case aired == 0:
		return Upcoming
	case withFile == aired:
		return Available
	case withFile == 0:
		return Missing
	default:
		return Partial
	}
}

func readMediaFiles(ctx context.Context, queries *sqlc.Queries, filter sqlc.ListCatalogFilesParams) (map[int32]*MediaFile, error) {
	rows, err := queries.ListCatalogFiles(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("read media files: %w", err)
	}
	files := make(map[int32]*MediaFile, len(rows))
	for _, row := range rows {
		file := &MediaFile{
			ID: row.ID, Path: row.Path, SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt.Time, AddedAt: row.AddedAt.Time,
			Quality:         string(row.Quality),
			QualityRevision: row.QualityRevision, ReleaseGroup: row.ReleaseGroup, Edition: row.Edition, SceneName: row.SceneName,
			TranscodePending: row.TranscodePending,
		}
		if row.MediaInfo != nil {
			if err := json.Unmarshal([]byte(*row.MediaInfo), &file.Snapshot); err != nil {
				return nil, fmt.Errorf("decode stored snapshot for %q: %w", row.Path, err)
			}
		}
		files[row.ID] = file
	}
	if len(files) == 0 {
		return files, nil
	}
	sidecars, err := queries.ListCatalogSubtitles(ctx, sqlc.ListCatalogSubtitlesParams(filter))
	if err != nil {
		return nil, fmt.Errorf("read subtitle files: %w", err)
	}
	for _, row := range sidecars {
		file := files[row.MediaFileID]
		subtitle := SubtitleFile{
			ID: row.ID, Path: row.Path, Language: string(row.Language), Format: subtitleFormat(row.Path),
			Forced: row.Forced, HearingImpaired: row.HearingImpaired, Origin: string(row.Origin), SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt.Time,
			Device: subtitleIdentityBits(row.Device), Inode: subtitleIdentityBits(row.Inode),
		}
		if row.Verdict != nil {
			subtitle.Verdict = string(*row.Verdict)
		}
		if row.Provider != nil {
			subtitle.Provider = string(*row.Provider)
		}
		if row.ProviderSubtitleID != nil {
			subtitle.ProviderSubtitleID = *row.ProviderSubtitleID
		}
		subtitle.Generation = subtitle.currentGeneration()
		file.Subtitles = append(file.Subtitles, subtitle)
	}
	return files, nil
}

func subtitleFormat(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	switch ext {
	case "srt":
		return "subrip"
	case "vtt":
		return "webvtt"
	case "sup":
		return "hdmv_pgs_subtitle"
	default:
		return ext
	}
}

func readTitleIssues(ctx context.Context, queries *sqlc.Queries, title refreshTitleID, path string) ([]tasks.StoredIssue, error) {
	rows, err := queries.ListTitleIssues(ctx, sqlc.ListTitleIssuesParams{Path: path, TitleScope: title.scope()})
	if err != nil {
		return nil, fmt.Errorf("read issues of %s: %w", title.scope(), err)
	}
	issues := make([]tasks.StoredIssue, 0, len(rows))
	for _, row := range rows {
		issues = append(issues, tasks.StoredIssue{
			ID: row.ID, Source: tasks.IssueSource(row.Source), Scope: row.Scope,
			Issue:       tasks.Issue{Subject: row.Subject, Reason: tasks.IssueReason(row.Reason), Params: row.Params},
			FirstSeenAt: row.FirstSeenAt.Time, DismissedAt: nullableTime(row.DismissedAt.Time, row.DismissedAt.Valid),
			NotifiedAt: nullableTime(row.NotifiedAt.Time, row.NotifiedAt.Valid),
		})
	}
	return issues, nil
}

// A detail read sees one database snapshot without contending on the mutation lock.
func (s *Store) readSnapshot(ctx context.Context, read func(*sqlc.Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		return read(s.queries.WithTx(tx))
	})
}

// UpdateMovie changes a movie's quality profile, minimum availability and original language
// override. An empty override follows TMDB.
func (l *Library) UpdateMovie(ctx context.Context, id, qualityProfileID int32, minimumAvailability MinimumAvailability, languageOverride string) error {
	switch minimumAvailability {
	case AvailabilityAnnounced, AvailabilityInCinemas, AvailabilityReleased:
	default:
		return fmt.Errorf("%w: unknown minimum availability %q", ErrInvalidArgument, minimumAvailability)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.store.validateProfileKind(ctx, qualityProfileID, MediaMovie); err != nil {
		return err
	}
	override, err := l.store.languageOverride(ctx, languageOverride)
	if err != nil {
		return err
	}
	changed, err := l.store.queries.UpdateCatalogMovie(ctx, sqlc.UpdateCatalogMovieParams{
		ID: id, QualityProfileID: qualityProfileID, MinimumAvailability: sqlc.MinimumAvailability(minimumAvailability), OriginalLanguageOverride: override,
	})
	return l.titleUpdated(refreshTitleID{kind: MediaMovie, id: id}, changed, err)
}

// UpdateSeries changes a series' quality profile, operator-controlled series type and original
// language override. An empty override follows TMDB.
func (l *Library) UpdateSeries(ctx context.Context, id, qualityProfileID int32, seriesType SeriesType, languageOverride string) error {
	switch seriesType {
	case SeriesStandard, SeriesDaily, SeriesAnime:
	default:
		return fmt.Errorf("%w: unknown series type %q", ErrInvalidArgument, seriesType)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.store.validateProfileKind(ctx, qualityProfileID, MediaSeries); err != nil {
		return err
	}
	override, err := l.store.languageOverride(ctx, languageOverride)
	if err != nil {
		return err
	}
	changed, err := l.store.queries.UpdateCatalogSeries(ctx, sqlc.UpdateCatalogSeriesParams{
		ID: id, QualityProfileID: qualityProfileID, SeriesType: sqlc.SeriesType(seriesType), OriginalLanguageOverride: override,
	})
	return l.titleUpdated(refreshTitleID{kind: MediaSeries, id: id}, changed, err)
}

func (s *Store) languageOverride(ctx context.Context, code string) (*sqlc.Language, error) {
	if code == "" {
		return nil, nil
	}
	supported, err := s.supportedLanguage(ctx, code)
	if err != nil {
		return nil, err
	}
	if !supported {
		return nil, fmt.Errorf("%w: unknown language %q", ErrInvalidArgument, code)
	}
	language := sqlc.Language(code)
	return &language, nil
}

// titleUpdated requests a refresh when the effective original language changed, so that the
// metadata language follows it.
func (l *Library) titleUpdated(title refreshTitleID, languageChanged bool, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %s", ErrNotFound, title.scope())
	}
	if err != nil {
		return fmt.Errorf("update %s: %w", title.scope(), err)
	}
	if languageChanged && l.refreshJob != nil {
		l.refreshJob.Request()
	}
	return nil
}

func (s *Store) validateProfileKind(ctx context.Context, id int32, kind MediaKind) error {
	actual, err := s.queries.ReadQualityProfileKind(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: quality profile %d", ErrNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("read quality profile %d: %w", id, err)
	}
	if MediaKind(actual) != kind {
		return fmt.Errorf("%w: quality profile %d is not for %s titles", ErrInvalidArgument, id, kind)
	}
	return nil
}
