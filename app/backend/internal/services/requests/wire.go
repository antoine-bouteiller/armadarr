package requests

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/requests"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/users"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/tmdb"
)

func titleKey(kind pb.LibraryMediaKind, id int32) core.TitleKey {
	var media library.MediaKind
	switch kind {
	case pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE:
		media = library.MediaMovie
	case pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES:
		media = library.MediaSeries
	}
	return core.TitleKey{Kind: media, TMDBID: id}
}

func encodeKind(kind library.MediaKind) pb.LibraryMediaKind {
	switch kind {
	case library.MediaMovie:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_MOVIE
	case library.MediaSeries:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_SERIES
	default:
		return pb.LibraryMediaKind_LIBRARY_MEDIA_KIND_UNSPECIFIED
	}
}

func encodeAvailability(value library.Availability) pb.LibraryAvailability {
	switch value {
	case library.Available:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_AVAILABLE
	case library.Partial:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_PARTIAL
	case library.Missing:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_MISSING
	case library.Upcoming:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_UPCOMING
	default:
		return pb.LibraryAvailability_LIBRARY_AVAILABILITY_UNSPECIFIED
	}
}

func encodeDiscover(rows []core.DiscoverRow) []*pb.DiscoverRow {
	lists := map[tmdb.List]pb.DiscoverList{
		tmdb.Trending: pb.DiscoverList_DISCOVER_LIST_TRENDING, tmdb.PopularMovies: pb.DiscoverList_DISCOVER_LIST_POPULAR_MOVIES,
		tmdb.PopularSeries: pb.DiscoverList_DISCOVER_LIST_POPULAR_SERIES, tmdb.UpcomingMovies: pb.DiscoverList_DISCOVER_LIST_UPCOMING_MOVIES,
	}
	out := make([]*pb.DiscoverRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, &pb.DiscoverRow{List: lists[row.List], Titles: encodePosters(row.Titles)})
	}
	return out
}

func encodePosters(titles []core.Poster) []*pb.DiscoverTitle {
	out := make([]*pb.DiscoverTitle, 0, len(titles))
	for _, title := range titles {
		out = append(out, &pb.DiscoverTitle{
			Kind: encodeKind(title.Key.Kind), TmdbId: title.Key.TMDBID, Name: title.Name, Year: title.Year, PosterPath: title.ImagePath,
			InLibrary: title.InLibrary, Availability: encodeAvailability(title.Availability), Requested: title.Requested,
		})
	}
	return out
}

func encodeSearch(rows []core.SearchRow) []*pb.SearchRow {
	kinds := map[tmdb.MediaType]pb.SearchKind{tmdb.MediaMovie: pb.SearchKind_SEARCH_KIND_MOVIE, tmdb.MediaSeries: pb.SearchKind_SEARCH_KIND_SERIES, tmdb.MediaPerson: pb.SearchKind_SEARCH_KIND_PERSON}
	out := make([]*pb.SearchRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, &pb.SearchRow{Kind: kinds[row.Type], TmdbId: row.TMDBID, Name: row.Name, Year: row.Year, ImagePath: row.ImagePath, InLibrary: row.InLibrary})
	}
	return out
}

func encodeTitle(title core.Title) *pb.TitleView {
	out := &pb.TitleView{
		Kind: encodeKind(title.Key.Kind), TmdbId: title.Key.TMDBID, Name: title.Name, Year: title.Year, PosterPath: title.ImagePath,
		BackdropPath: title.BackdropPath, Certification: title.Certification, RuntimeMinutes: title.RuntimeMinutes, Genres: title.Genres,
		OriginalLanguage: title.OriginalLanguage, Rating: title.Rating, Votes: title.Votes, InLibrary: title.InLibrary,
		Availability: encodeAvailability(title.Availability), Requested: title.Requested, Tagline: title.Tagline, Overview: title.Overview,
		Details: encodeDetails(title.Details), Recommendations: encodePosters(title.Recommendations), Similar: encodePosters(title.Similar),
		PlexUrl: title.PlexURL,
	}
	for _, crew := range title.Crew {
		out.Crew = append(out.Crew, &pb.TitleCrewMember{Name: crew.Name, Jobs: crew.Jobs})
	}
	for _, member := range title.Cast {
		out.Cast = append(out.Cast, &pb.TitleCastMember{Name: member.Name, Character: member.Character, ProfilePath: member.ProfilePath})
	}
	for _, season := range title.Seasons {
		out.Seasons = append(out.Seasons, encodeSeason(season))
	}
	return out
}

func encodeDetails(details core.Details) *pb.TitleDetails {
	out := &pb.TitleDetails{
		Status: details.Status, FirstAirDate: details.FirstAirDate, NextAirDate: details.NextAirDate, LastAirDate: details.LastAirDate,
		Budget: details.Budget, Revenue: details.Revenue, ProductionCountries: details.ProductionCountries, Companies: details.Companies,
		ImdbId: details.IMDbID, TvdbId: details.TVDBID, TrailerKey: details.TrailerKey,
	}
	types := map[int]pb.TitleReleaseType{3: pb.TitleReleaseType_TITLE_RELEASE_TYPE_THEATRICAL, 4: pb.TitleReleaseType_TITLE_RELEASE_TYPE_DIGITAL, 5: pb.TitleReleaseType_TITLE_RELEASE_TYPE_PHYSICAL}
	for _, date := range details.ReleaseDates {
		out.ReleaseDates = append(out.ReleaseDates, &pb.TitleReleaseDate{Type: types[date.Type], Date: date.Date})
	}
	return out
}

func encodeSeason(season core.Season) *pb.TitleSeason {
	out := &pb.TitleSeason{Number: season.Number, EpisodeCount: season.EpisodeCount, NextAirDate: season.AirDate, State: pb.TitleSeasonState_TITLE_SEASON_STATE_NOT_WANTED}
	switch {
	case season.Selected:
		out.State = pb.TitleSeasonState_TITLE_SEASON_STATE_SELECTED
		out.Availability = encodeAvailability(season.Availability)
	case season.Requested:
		out.State = pb.TitleSeasonState_TITLE_SEASON_STATE_REQUESTED
	}
	return out
}

func encodeItem(item core.Item) *pb.MediaRequest {
	statuses := map[core.Status]pb.RequestStatus{core.Pending: pb.RequestStatus_REQUEST_STATUS_PENDING, core.Approved: pb.RequestStatus_REQUEST_STATUS_APPROVED, core.Declined: pb.RequestStatus_REQUEST_STATUS_DECLINED}
	out := &pb.MediaRequest{
		Id: item.ID, Kind: encodeKind(item.Title.Key.Kind), TmdbId: item.Title.Key.TMDBID, Name: item.Title.Name, Year: item.Title.Year, PosterPath: item.Title.ImagePath,
		Seasons: item.Seasons, Status: statuses[item.Status], RequestedAt: timestamppb.New(item.RequestedAt), InLibrary: item.Title.InLibrary, Availability: encodeAvailability(item.Title.Availability),
	}
	if item.DecidedAt != nil {
		out.DecidedAt = timestamppb.New(*item.DecidedAt)
	}
	return out
}

func encodeUsers(accounts []users.User) []*pb.RequestUser {
	out := make([]*pb.RequestUser, 0, len(accounts))
	for _, user := range accounts {
		out = append(out, &pb.RequestUser{Id: user.ID, Email: user.Email, CreatedAt: timestamppb.New(user.CreatedAt), AutoApprove: user.AutoApprove, RequestCount: user.RequestCount})
	}
	return out
}
