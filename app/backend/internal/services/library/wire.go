package library

import (
	"math"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/evaluation"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/issuewire"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/services/internal/subtitlewire"
)

func encodeKind(kind core.MediaKind) pb.LibraryMediaKind {
	switch kind {
	case core.MediaMovie:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE
	case core.MediaSeries:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES
	default:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_UNSPECIFIED
	}
}

func decodeKind(kind pb.LibraryMediaKind) core.MediaKind {
	switch kind {
	case pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE:
		return core.MediaMovie
	case pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES:
		return core.MediaSeries
	default:
		return ""
	}
}

func encodeMovieSummary(movie core.Movie) *pb.MovieSummary {
	return &pb.MovieSummary{
		Id: movie.ID, Title: movie.Title.Title, Year: valueOrZero(movie.Year), PosterPath: valueOrZero(movie.PosterPath), Missing: movie.Missing,
		HasFile: movie.HasFile, TmdbId: movie.TMDBID,
	}
}

func encodeSeriesSummary(series core.Series) *pb.SeriesSummary {
	return &pb.SeriesSummary{
		Id: series.ID, Title: series.Title.Title, Year: valueOrZero(series.Year), PosterPath: valueOrZero(series.PosterPath),
		Status: encodeSeriesStatus(series.Status), Availability: encodeAvailability(series.Availability), TmdbId: series.TMDBID,
	}
}

func encodeRecentTitle(title core.RecentTitle) *pb.RecentTitle {
	return &pb.RecentTitle{
		Kind: encodeKind(title.Kind), Id: title.ID, TmdbId: title.TMDBID, Title: title.Title,
		Year: valueOrZero(title.Year), PosterPath: valueOrZero(title.PosterPath), AddedAt: timestamppb.New(title.AddedAt),
	}
}

func encodeMovie(movie core.Movie, scores map[int32]evaluation.Score, missing []*pb.SubtitleWant) *pb.Movie {
	return &pb.Movie{
		Summary: encodeMovieSummary(movie), TmdbId: movie.TMDBID, Overview: movie.Overview, Overviews: encodeOverviews(movie.Overviews),
		RuntimeMinutes: valueOrZero(movie.RuntimeMinutes), OriginalLanguage: movie.OriginalLanguage, Path: movie.Path,
		TmdbOriginalLanguage: movie.TMDBOriginalLanguage, OriginalLanguageOverride: movie.OriginalLanguageOverride,
		QualityProfileId: movie.QualityProfileID, MinimumAvailability: encodeMinimumAvailability(movie.MinimumAvailability),
		File: encodeFile(movie.File, scores, missing), Issues: encodeIssues(movie.Issues), TmdbRating: encodeRating(movie.TMDBRating, movie.TMDBVotes),
	}
}

func encodeOverviews(overviews map[string]string) map[string]string {
	result := make(map[string]string, len(overviews))
	for locale, overview := range overviews {
		if overview != "" {
			result[locale] = overview
		}
	}
	return result
}

func encodeRating(score *float32, votes *int32) *pb.TitleRating {
	if score == nil || votes == nil {
		return nil
	}
	return &pb.TitleRating{Score: *score, Votes: *votes}
}

func encodeSeries(series core.Series, scores map[int32]evaluation.Score, missing map[int32][]*pb.SubtitleWant) *pb.Series {
	result := &pb.Series{
		Summary: encodeSeriesSummary(series), TmdbId: series.TMDBID, TvdbId: series.TVDBID, Overview: series.Overview, Overviews: encodeOverviews(series.Overviews),
		RuntimeMinutes: valueOrZero(series.RuntimeMinutes), OriginalLanguage: series.OriginalLanguage, Path: series.Path,
		TmdbOriginalLanguage: series.TMDBOriginalLanguage, OriginalLanguageOverride: series.OriginalLanguageOverride,
		QualityProfileId: series.QualityProfileID, SeriesType: encodeSeriesType(series.SeriesType), Issues: encodeIssues(series.Issues),
		TmdbRating: encodeRating(series.TMDBRating, series.TMDBVotes),
	}
	files := make(map[int32]bool)
	for _, source := range series.Seasons {
		season := &pb.SeriesSeason{Number: source.Number, Selected: source.Selected, Availability: encodeAvailability(source.Availability)}
		for _, entry := range source.Episodes {
			episode := &pb.SeriesEpisode{Id: entry.ID, Number: entry.Number, Title: entry.Title, Overview: entry.Overview, Missing: entry.Missing}
			if entry.AiredAt != nil {
				episode.AiredAt = timestamppb.New(*entry.AiredAt)
			}
			if entry.File != nil {
				episode.FileId = entry.File.ID
				if !files[entry.File.ID] {
					result.Files = append(result.Files, encodeFile(entry.File, scores, missing[entry.File.ID]))
					files[entry.File.ID] = true
				}
			}
			season.Episodes = append(season.Episodes, episode)
		}
		result.Seasons = append(result.Seasons, season)
	}
	return result
}

func missingSubtitles(file *core.MediaFile, languages core.Languages, originalLanguage string, now time.Time) []*pb.SubtitleWant {
	if file == nil || !subtitles.Ready(file) {
		return nil
	}
	wants := subtitles.Wanted(languages, originalLanguage, file.AddedAt, now)
	var missing []*pb.SubtitleWant
	for _, want := range subtitles.Missing(wants, file.Subtitles) {
		missing = append(missing, &pb.SubtitleWant{Language: want.Language, Forced: want.Forced})
	}
	return missing
}

func encodeFile(file *core.MediaFile, scores map[int32]evaluation.Score, missing []*pb.SubtitleWant) *pb.LibraryMediaFile {
	if file == nil {
		return nil
	}
	result := &pb.LibraryMediaFile{
		Id: file.ID, Path: file.Path, SizeBytes: file.SizeBytes, Quality: file.Quality, QualityRevision: file.QualityRevision,
		ReleaseGroup: valueOrZero(file.ReleaseGroup), Edition: valueOrZero(file.Edition), MediaInfo: encodeSnapshot(file.Snapshot),
		MissingSubtitles: missing, TranscodePending: file.TranscodePending,
	}
	if score, ok := scores[file.ID]; ok {
		result.FormatScore = &score.Value
		for _, format := range score.MatchedFormats {
			result.MatchedFormats = append(result.MatchedFormats, &pb.LibraryMatchedFormat{Name: format.Name, Value: format.Value})
		}
	}
	for _, sub := range file.Subtitles {
		result.SubtitleFiles = append(result.SubtitleFiles, subtitlewire.Encode(sub))
	}
	return result
}

func encodeSnapshot(snapshot *ffprobe.Snapshot) *pb.MediaSnapshot {
	if snapshot == nil {
		return nil
	}
	result := &pb.MediaSnapshot{Container: snapshot.Container, Tracks: make([]*pb.MediaTrack, 0, len(snapshot.Tracks))}
	for _, track := range snapshot.Tracks {
		result.Tracks = append(result.Tracks, &pb.MediaTrack{
			Index: wireNumber(track.Index), Kind: track.Kind, Codec: track.Codec, Profile: track.Profile, Language: track.Language, Title: track.Title,
			Width: wireNumber(track.Width), Height: wireNumber(track.Height), BitDepth: wireNumber(track.BitDepth),
			ColorTransfer: track.ColorTransfer, ColorPrimaries: track.ColorPrimaries, DolbyVisionProfile: wireNumber(track.DolbyVisionProfile),
			Hdr10Plus: track.HDR10Plus, Stereo_3D: track.Stereo3D, Channels: wireNumber(track.Channels), ChannelLayout: track.ChannelLayout,
			Default: track.Default, Forced: track.Forced, HearingImpaired: track.HearingImpaired,
		})
	}
	return result
}

func encodeIssues(issues []tasks.StoredIssue) []*pb.Issue {
	result := make([]*pb.Issue, 0, len(issues))
	for _, issue := range issues {
		result = append(result, issuewire.Encode(&issue))
	}
	return result
}

func encodeAvailability(value core.Availability) pb.LibraryAvailability {
	switch value {
	case core.Available:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_AVAILABLE
	case core.Partial:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_PARTIAL
	case core.Missing:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_MISSING
	case core.Upcoming:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_UPCOMING
	default:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_UNSPECIFIED
	}
}

func encodeSeriesStatus(status core.SeriesStatus) pb.SeriesStatus {
	switch status {
	case core.SeriesUpcoming:
		return pb.SeriesStatus_SERIES_STATUS_UPCOMING
	case core.SeriesContinuing:
		return pb.SeriesStatus_SERIES_STATUS_CONTINUING
	case core.SeriesEnded:
		return pb.SeriesStatus_SERIES_STATUS_ENDED
	default:
		return pb.SeriesStatus_SERIES_STATUS_UNSPECIFIED
	}
}

func encodeSeriesType(value core.SeriesType) pb.SeriesType {
	switch value {
	case core.SeriesStandard:
		return pb.SeriesType_SERIES_TYPE_STANDARD
	case core.SeriesDaily:
		return pb.SeriesType_SERIES_TYPE_DAILY
	case core.SeriesAnime:
		return pb.SeriesType_SERIES_TYPE_ANIME
	default:
		return pb.SeriesType_SERIES_TYPE_UNSPECIFIED
	}
}

func decodeSeriesType(value pb.SeriesType) core.SeriesType {
	switch value {
	case pb.SeriesType_SERIES_TYPE_STANDARD:
		return core.SeriesStandard
	case pb.SeriesType_SERIES_TYPE_DAILY:
		return core.SeriesDaily
	case pb.SeriesType_SERIES_TYPE_ANIME:
		return core.SeriesAnime
	default:
		return ""
	}
}

func valueOrZero[T any](value *T) T {
	if value != nil {
		return *value
	}
	var zero T
	return zero
}

func encodeRoot(root core.RootFolder) *pb.RootFolder {
	return &pb.RootFolder{Id: root.ID, MediaKind: encodeKind(root.Kind), Path: root.Path, TitleCount: root.TitleCount}
}

func encodeSearchResult(title core.SearchResult) *pb.TitleSearchResult {
	return &pb.TitleSearchResult{TmdbId: wireNumber(title.TMDBID), Title: title.Title, Year: wireNumber(title.Year), Overview: title.Overview, PosterPath: title.PosterPath, LibraryId: title.LibraryID}
}

func wireNumber(number int) int32 {
	if number < 0 || number > math.MaxInt32 {
		return 0
	}
	return int32(number)
}

func encodeMinimumAvailability(value core.MinimumAvailability) pb.MinimumAvailability {
	switch value {
	case core.AvailabilityAnnounced:
		return pb.MinimumAvailability_MINIMUM_AVAILABILITY_ANNOUNCED
	case core.AvailabilityInCinemas:
		return pb.MinimumAvailability_MINIMUM_AVAILABILITY_IN_CINEMAS
	case core.AvailabilityReleased:
		return pb.MinimumAvailability_MINIMUM_AVAILABILITY_RELEASED
	default:
		return pb.MinimumAvailability_MINIMUM_AVAILABILITY_UNSPECIFIED
	}
}

func decodeMinimumAvailability(value pb.MinimumAvailability) core.MinimumAvailability {
	switch value {
	case pb.MinimumAvailability_MINIMUM_AVAILABILITY_ANNOUNCED:
		return core.AvailabilityAnnounced
	case pb.MinimumAvailability_MINIMUM_AVAILABILITY_IN_CINEMAS:
		return core.AvailabilityInCinemas
	case pb.MinimumAvailability_MINIMUM_AVAILABILITY_RELEASED:
		return core.AvailabilityReleased
	default:
		return ""
	}
}

func encodeDefaults(defaults core.AddDefaults) *pb.LibraryAddDefaults {
	return &pb.LibraryAddDefaults{
		Movie: &pb.MovieAddDefaults{
			RootFolderId: defaults.Movie.RootFolderID, QualityProfileId: defaults.Movie.QualityProfileID,
			MinimumAvailability: encodeMinimumAvailability(defaults.Movie.MinimumAvailability),
		},
		Series: &pb.SeriesAddDefaults{
			RootFolderId: defaults.Series.RootFolderID, QualityProfileId: defaults.Series.QualityProfileID, SeasonFolder: defaults.Series.SeasonFolder,
		},
	}
}

func decodeDefaults(defaults *pb.LibraryAddDefaults) core.AddDefaults {
	movie, series := defaults.GetMovie(), defaults.GetSeries()
	result := core.AddDefaults{
		Movie: core.MovieDefaults{
			RootFolderID: movie.GetRootFolderId(), QualityProfileID: movie.GetQualityProfileId(),
			MinimumAvailability: decodeMinimumAvailability(movie.GetMinimumAvailability()),
		},
		Series: core.SeriesDefaults{RootFolderID: series.GetRootFolderId(), QualityProfileID: series.GetQualityProfileId()},
	}
	if series != nil {
		result.Series.SeasonFolder = series.SeasonFolder
	}
	return result
}
