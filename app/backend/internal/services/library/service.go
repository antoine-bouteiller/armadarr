// Package library serves the private catalog and its settings.
package library

import (
	"context"
	"errors"
	"os"
	"strconv"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

type fileScorer interface {
	FileScores(ctx context.Context, title core.Title, kind core.MediaKind, files []*core.MediaFile) (map[int32]evaluation.Score, error)
}

// Service delegates both library services to one catalog.
type Service struct {
	catalog *core.Library
	scorer  fileScorer
	now     func() time.Time
}

// New builds the handlers for catalog. scorer scores media files against their title's profile.
func New(catalog *core.Library, scorer fileScorer) *Service {
	return &Service{catalog: catalog, scorer: scorer, now: time.Now}
}

// Register mounts both library services.
func (s *Service) Register(server *connect.Server) {
	armadarrv1connect.RegisterLibraryServiceHandler(server, s)
	armadarrv1connect.RegisterLibrarySettingsServiceHandler(server, s)
}

// ListMovies lists every movie with its Missing state.
func (s *Service) ListMovies(ctx context.Context, _ *pb.ListMoviesRequest) (*pb.ListMoviesResponse, error) {
	movies, err := s.catalog.ListMovies(ctx)
	if err != nil {
		return nil, rpcError(err, "could not list movies")
	}
	result := &pb.ListMoviesResponse{Movies: make([]*pb.MovieSummary, 0, len(movies))}
	for _, movie := range movies {
		result.Movies = append(result.Movies, encodeMovieSummary(movie))
	}
	return result, nil
}

// GetLibraryOverview returns the catalog counts and the newest titles.
func (s *Service) GetLibraryOverview(ctx context.Context, _ *pb.GetLibraryOverviewRequest) (*pb.GetLibraryOverviewResponse, error) {
	overview, err := s.catalog.GetOverview(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read library overview")
	}
	result := &pb.GetLibraryOverviewResponse{
		MovieCount: overview.MovieCount, SeriesCount: overview.SeriesCount, EpisodeCount: overview.EpisodeCount,
		RecentlyAdded: make([]*pb.RecentTitle, 0, len(overview.RecentlyAdded)),
	}
	for _, title := range overview.RecentlyAdded {
		result.RecentlyAdded = append(result.RecentlyAdded, encodeRecentTitle(title))
	}
	return result, nil
}

// GetMovie reads the stored movie and file snapshot without probing.
func (s *Service) GetMovie(ctx context.Context, req *pb.GetMovieRequest) (*pb.GetMovieResponse, error) {
	movie, err := s.catalog.GetMovie(ctx, req.GetId())
	if err != nil {
		return nil, rpcError(err, "could not read movie")
	}
	var files []*core.MediaFile
	if movie.File != nil {
		files = append(files, movie.File)
	}
	scores, err := s.scorer.FileScores(ctx, movie.Title, core.MediaMovie, files)
	if err != nil {
		return nil, rpcError(err, "could not score movie file")
	}
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read languages")
	}
	missing := missingSubtitles(movie.File, languages, movie.OriginalLanguage, s.now())
	return &pb.GetMovieResponse{Movie: encodeMovie(movie, scores, missing)}, nil
}

// ListSeries reports file coverage across each series' selected seasons.
func (s *Service) ListSeries(ctx context.Context, _ *pb.ListSeriesRequest) (*pb.ListSeriesResponse, error) {
	all, err := s.catalog.ListSeries(ctx)
	if err != nil {
		return nil, rpcError(err, "could not list series")
	}
	result := &pb.ListSeriesResponse{Series: make([]*pb.SeriesSummary, 0, len(all))}
	for _, series := range all {
		result.Series = append(result.Series, encodeSeriesSummary(series))
	}
	return result, nil
}

// GetSeries returns seasons and their links to catalogued media files.
func (s *Service) GetSeries(ctx context.Context, req *pb.GetSeriesRequest) (*pb.GetSeriesResponse, error) {
	series, err := s.catalog.GetSeries(ctx, req.GetId())
	if err != nil {
		return nil, rpcError(err, "could not read series")
	}
	var files []*core.MediaFile
	links := make(map[int32]int)
	for _, season := range series.Seasons {
		for _, episode := range season.Episodes {
			if episode.File != nil {
				if links[episode.File.ID] == 0 {
					files = append(files, episode.File)
				}
				links[episode.File.ID]++
			}
		}
	}
	scores, err := s.scorer.FileScores(ctx, series.Title, core.MediaSeries, files)
	if err != nil {
		return nil, rpcError(err, "could not score series files")
	}
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read languages")
	}
	now := s.now()
	missing := make(map[int32][]*pb.SubtitleWant)
	for _, file := range files {
		if links[file.ID] == 1 {
			missing[file.ID] = missingSubtitles(file, languages, series.OriginalLanguage, now)
		}
	}
	return &pb.GetSeriesResponse{Series: encodeSeries(series, scores, missing)}, nil
}

// SearchTitles annotates ranked TMDB results with matching catalog IDs.
func (s *Service) SearchTitles(ctx context.Context, req *pb.SearchTitlesRequest) (*pb.SearchTitlesResponse, error) {
	list, err := s.catalog.SearchTitles(ctx, decodeKind(req.GetMediaKind()), req.GetQuery(), int(req.GetYear()))
	if err != nil {
		return nil, rpcError(err, "could not search title metadata")
	}
	results := make([]*pb.TitleSearchResult, 0, len(list))
	for _, title := range list {
		results = append(results, encodeSearchResult(title))
	}
	return &pb.SearchTitlesResponse{Titles: results}, nil
}

// MatchFolder catalogues an existing folder without moving it.
func (s *Service) MatchFolder(ctx context.Context, req *pb.MatchFolderRequest) (*pb.MatchFolderResponse, error) {
	id, err := s.catalog.MatchFolder(ctx, core.MatchFolderRequest{
		RootFolderID: req.GetRootFolderId(), FolderName: req.GetFolderName(), TMDBID: int(req.GetTmdbId()), QualityProfileID: req.GetQualityProfileId(),
	})
	if err != nil {
		var provider *core.MetadataError
		if errors.As(err, &provider) && provider.Provider == "tmdb" && errors.Is(err, core.ErrMetadataNotFound) {
			return nil, rpcerror.New(connect.CodeNotFound, "tmdb_title_not_found", err.Error(), map[string]string{
				"id": strconv.FormatInt(int64(req.GetTmdbId()), 10), "error": provider.Cause().Error(),
			})
		}
		return nil, rpcError(err, "could not match folder")
	}
	return &pb.MatchFolderResponse{Id: id}, nil
}

// UpdateMovie sets the movie's quality profile, release threshold and original language override.
func (s *Service) UpdateMovie(ctx context.Context, req *pb.UpdateMovieRequest) (*pb.UpdateMovieResponse, error) {
	if err := s.catalog.UpdateMovie(ctx, req.GetId(), req.GetQualityProfileId(), decodeMinimumAvailability(req.GetMinimumAvailability()), req.GetOriginalLanguageOverride()); err != nil {
		return nil, rpcError(err, "could not update movie")
	}
	return &pb.UpdateMovieResponse{}, nil
}

// UpdateSeries sets the series' quality profile, episode matching type and original language override.
func (s *Service) UpdateSeries(ctx context.Context, req *pb.UpdateSeriesRequest) (*pb.UpdateSeriesResponse, error) {
	if err := s.catalog.UpdateSeries(ctx, req.GetId(), req.GetQualityProfileId(), decodeSeriesType(req.GetSeriesType()), req.GetOriginalLanguageOverride()); err != nil {
		return nil, rpcError(err, "could not update series")
	}
	return &pb.UpdateSeriesResponse{}, nil
}

// PreviewRemoveSeason returns the file inventory the operator must confirm.
func (s *Service) PreviewRemoveSeason(ctx context.Context, req *pb.PreviewRemoveSeasonRequest) (*pb.PreviewRemoveSeasonResponse, error) {
	preview, err := s.catalog.PreviewRemoveSeason(ctx, req.GetSeriesId(), req.GetSeasonNumber())
	if err != nil {
		return nil, rpcError(err, "could not preview season removal")
	}
	return &pb.PreviewRemoveSeasonResponse{Paths: preview.Paths, PreviewToken: preview.Token, SharedVideo: preview.SharedVideo}, nil
}

// RemoveSeason deselects the season and removes the confirmed files.
func (s *Service) RemoveSeason(ctx context.Context, req *pb.RemoveSeasonRequest) (*pb.RemoveSeasonResponse, error) {
	if err := s.catalog.RemoveSeason(ctx, req.GetSeriesId(), req.GetSeasonNumber(), req.GetPreviewToken()); err != nil {
		return nil, rpcError(err, "could not remove every file or save the season removal; check the series and Issues")
	}
	return &pb.RemoveSeasonResponse{}, nil
}

// DeleteTitle deletes a title at the path shown to the operator.
func (s *Service) DeleteTitle(ctx context.Context, req *pb.DeleteTitleRequest) (*pb.DeleteTitleResponse, error) {
	if err := s.catalog.DeleteTitle(ctx, decodeKind(req.GetMediaKind()), req.GetId(), req.GetConfirmedPath()); err != nil {
		return nil, rpcError(err, "could not delete title")
	}
	return &pb.DeleteTitleResponse{}, nil
}

// RefreshTitle refreshes one title without applying the job's eligibility policy.
func (s *Service) RefreshTitle(ctx context.Context, req *pb.RefreshTitleRequest) (*pb.RefreshTitleResponse, error) {
	if err := s.catalog.RefreshTitle(ctx, decodeKind(req.GetMediaKind()), req.GetId()); err != nil {
		return nil, rpcError(err, "could not refresh title")
	}
	return &pb.RefreshTitleResponse{}, nil
}

// DeleteIssueFile deletes the file a library scan issue reports.
func (s *Service) DeleteIssueFile(ctx context.Context, req *pb.DeleteIssueFileRequest) (*pb.DeleteIssueFileResponse, error) {
	if err := s.catalog.DeleteIssueFile(ctx, req.GetIssueId()); err != nil {
		return nil, rpcError(err, "could not delete file")
	}
	return &pb.DeleteIssueFileResponse{}, nil
}

// ListRootFolders lists registered roots with their title counts.
func (s *Service) ListRootFolders(ctx context.Context, _ *pb.ListRootFoldersRequest) (*pb.ListRootFoldersResponse, error) {
	roots, err := s.catalog.ListRootFolders(ctx)
	if err != nil {
		return nil, rpcError(err, "could not list root folders")
	}
	result := &pb.ListRootFoldersResponse{RootFolders: make([]*pb.RootFolder, 0, len(roots))}
	for _, root := range roots {
		result.RootFolders = append(result.RootFolders, encodeRoot(root))
	}
	return result, nil
}

// AddRootFolder registers a writable, non-overlapping directory.
func (s *Service) AddRootFolder(ctx context.Context, req *pb.AddRootFolderRequest) (*pb.AddRootFolderResponse, error) {
	root, err := s.catalog.AddRootFolder(ctx, decodeKind(req.GetMediaKind()), req.GetPath())
	if err != nil {
		if errors.Is(err, core.ErrAlreadyExists) {
			return nil, rpcerror.New(connect.CodeAlreadyExists, "root_folder_already_registered", err.Error(), map[string]string{"path": req.GetPath()})
		}
		var pathErrno syscall.Errno
		if errors.Is(err, core.ErrInvalidArgument) && errors.As(err, &pathErrno) {
			return nil, rpcerror.New(connect.CodeInvalidArgument, "library_path_access_failed", err.Error(), map[string]string{
				"path": req.GetPath(), "error": pathErrno.Error(),
			})
		}
		return nil, rpcError(err, "could not register root folder")
	}
	return &pb.AddRootFolderResponse{RootFolder: encodeRoot(root)}, nil
}

// DeleteRootFolder unregisters a root without deleting media.
func (s *Service) DeleteRootFolder(ctx context.Context, req *pb.DeleteRootFolderRequest) (*pb.DeleteRootFolderResponse, error) {
	if err := s.catalog.DeleteRootFolder(ctx, req.GetId()); err != nil {
		return nil, rpcError(err, "could not unregister root folder")
	}
	return &pb.DeleteRootFolderResponse{}, nil
}

// GetAddDefaults returns stored choices separately from effective defaults.
func (s *Service) GetAddDefaults(ctx context.Context, _ *pb.GetAddDefaultsRequest) (*pb.GetAddDefaultsResponse, error) {
	configured, effective, err := s.catalog.GetAddDefaults(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read add defaults")
	}
	return &pb.GetAddDefaultsResponse{Defaults: encodeDefaults(effective), Configured: encodeDefaults(configured)}, nil
}

// UpdateAddDefaults stores the choices used for new titles.
func (s *Service) UpdateAddDefaults(ctx context.Context, req *pb.UpdateAddDefaultsRequest) (*pb.UpdateAddDefaultsResponse, error) {
	settings := req.GetDefaults()
	if movie := settings.GetMovie(); movie.GetMinimumAvailability() != pb.MinimumAvailability_MINIMUM_AVAILABILITY_UNSPECIFIED && decodeMinimumAvailability(movie.GetMinimumAvailability()) == "" {
		return nil, rpcerror.New(connect.CodeInvalidArgument, "minimum_availability_invalid", "unknown minimum availability", nil)
	}
	if err := s.catalog.UpdateAddDefaults(ctx, decodeDefaults(settings)); err != nil {
		return nil, rpcError(err, "could not save add defaults")
	}
	return &pb.UpdateAddDefaultsResponse{}, nil
}

// GetLanguages returns the title languages setting and the codes it accepts.
func (s *Service) GetLanguages(ctx context.Context, _ *pb.GetLanguagesRequest) (*pb.GetLanguagesResponse, error) {
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return nil, rpcError(err, "could not read languages")
	}
	return &pb.GetLanguagesResponse{
		Languages: &pb.TitleLanguages{Native: languages.Native, Foreign: languages.Foreign},
		Offered:   core.MetadataLanguages(),
	}, nil
}

// UpdateLanguages stores the title languages setting.
func (s *Service) UpdateLanguages(ctx context.Context, req *pb.UpdateLanguagesRequest) (*pb.UpdateLanguagesResponse, error) {
	languages := core.Languages{Native: req.GetLanguages().GetNative(), Foreign: req.GetLanguages().GetForeign()}
	if err := s.catalog.UpdateLanguages(ctx, languages); err != nil {
		return nil, rpcError(err, "could not save languages")
	}
	return &pb.UpdateLanguagesResponse{}, nil
}

func rpcError(err error, internalMessage string) error {
	var conflict *core.EpisodeNumberConflict
	var provider *core.MetadataError
	var pathError *os.PathError
	switch {
	case errors.Is(err, core.ErrInvalidArgument):
		if errors.As(err, &pathError) {
			return rpcerror.New(connect.CodeInvalidArgument, "library_path_access_failed", err.Error(), map[string]string{
				"path": pathError.Path, "error": pathError.Err.Error(),
			})
		}
		return rpcerror.New(connect.CodeInvalidArgument, "library_input_invalid", err.Error(), nil)
	case errors.Is(err, core.ErrNotFound):
		return rpcerror.New(connect.CodeNotFound, "library_item_not_found", err.Error(), nil)
	case errors.Is(err, core.ErrAlreadyExists):
		return rpcerror.New(connect.CodeAlreadyExists, "library_item_already_exists", err.Error(), nil)
	case errors.Is(err, core.ErrNoTVDBID):
		return rpcerror.New(connect.CodeFailedPrecondition, "series_tvdb_id_missing", err.Error(), nil)
	case errors.Is(err, core.ErrTVDBIDInUse):
		return rpcerror.New(connect.CodeFailedPrecondition, "series_tvdb_id_in_use", err.Error(), nil)
	case errors.As(err, &conflict):
		return rpcerror.New(connect.CodeFailedPrecondition, "episode_number_conflict", err.Error(), map[string]string{
			"season": strconv.FormatInt(int64(conflict.SeasonNumber), 10), "episode": strconv.FormatInt(int64(conflict.EpisodeNumber), 10),
			"retainedId": strconv.FormatInt(int64(conflict.RetainedTVDBID), 10), "incomingId": strconv.FormatInt(int64(conflict.IncomingTVDBID), 10),
		})
	case errors.Is(err, core.ErrFailedPrecondition):
		return rpcerror.New(connect.CodeFailedPrecondition, "library_state_conflict", err.Error(), nil)
	case errors.As(err, &provider):
		if errors.Is(err, core.ErrUnsupportedLanguage) {
			return rpcerror.New(connect.CodeUnavailable, "library_original_language_unsupported", err.Error(), nil)
		}
		return rpcerror.New(connect.CodeUnavailable, "library_metadata_unavailable", err.Error(), map[string]string{"error": provider.Cause().Error()})
	case errors.Is(err, core.ErrRootUnavailable):
		return connect.NewError(connect.CodeInternal, err.Error())
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error())
	default:
		return connect.NewError(connect.CodeInternal, internalMessage)
	}
}
