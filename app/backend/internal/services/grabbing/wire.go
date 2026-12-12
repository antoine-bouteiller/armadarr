package grabbing

import (
	"slices"

	"connectrpc.com/connect/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	core "github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/rpcerror"
)

func decodeTarget(req *pb.SearchRequest) (core.Target, error) {
	switch target := req.GetTarget().(type) {
	case *pb.SearchRequest_MovieId:
		if target.MovieId > 0 {
			return core.Target{MovieID: target.MovieId}, nil
		}
	case *pb.SearchRequest_Season:
		if target.Season.GetSeriesId() > 0 && target.Season.GetSeasonNumber() >= 0 {
			season := target.Season.GetSeasonNumber()
			return core.Target{SeriesID: target.Season.GetSeriesId(), Season: &season}, nil
		}
	case *pb.SearchRequest_EpisodeId:
		if target.EpisodeId > 0 {
			return core.Target{EpisodeID: target.EpisodeId}, nil
		}
	}
	return core.Target{}, rpcerror.New(connect.CodeInvalidArgument, "grab_target_required", "Choose a library movie, season or episode.", nil)
}

func decodeCorrection(entry *cachedOffer, req *pb.GrabRequest) (*activity.Media, error) {
	if entry.matches {
		if req.GetCorrection() == nil {
			return nil, nil
		}
		return nil, rpcerror.New(connect.CodeInvalidArgument, "grab_correction_unnecessary", "A matching release does not need a correction.", nil)
	}
	target := entry.target
	switch correction := req.GetCorrection().(type) {
	case *pb.GrabRequest_MovieId:
		if target.MovieID > 0 && correction.MovieId == target.MovieID {
			return &activity.Media{MovieID: target.MovieID}, nil
		}
	case *pb.GrabRequest_Episodes:
		ids := correction.Episodes.GetEpisodeIds()
		if target.EpisodeID > 0 && len(ids) == 1 && ids[0] == target.EpisodeID {
			return &activity.Media{EpisodeIDs: slices.Clone(ids)}, nil // core resolves the series from the saved episode target
		}
		if target.Season != nil && validEpisodeIDs(ids) {
			return &activity.Media{SeriesID: target.SeriesID, EpisodeIDs: slices.Clone(ids)}, nil
		}
	}
	return nil, rpcerror.New(connect.CodeInvalidArgument, "grab_coverage_confirmation_required", "Confirm the searched movie or exact episodes before grabbing this release.", nil)
}

func validEpisodeIDs(ids []int32) bool {
	seen := make(map[int32]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; id <= 0 || ok {
			return false
		}
		seen[id] = struct{}{}
	}
	return len(ids) > 0
}

func encodeOffer(handle string, offer *core.Offer) *pb.GrabOffer {
	title, indexer := offer.DisplayNames()
	row := &pb.GrabOffer{
		Handle: handle, ReleaseTitle: title,
		IndexerName: indexer, AlsoListedBy: offer.AlsoListedByNames(), Quality: offer.Quality,
		MatchesTarget: offer.MatchesTarget, QualityAllowed: offer.Verdict.QualityAllowed,
		Reasons: slices.Clone(offer.Reasons), SuggestedEpisodeIds: slices.Clone(offer.SuggestedEpisodeIDs),
	}
	if v := offer.Release.SizeBytes; v > 0 {
		row.SizeBytes = &v
	}
	if v := int64(offer.Release.Seeders); v >= 0 {
		row.Seeders = &v
	}
	if v := int64(offer.Release.Leechers); v >= 0 {
		row.Leechers = &v
	}
	if score := offer.Verdict.Score; score.Known {
		row.Score = &score.Value
	}
	for _, format := range offer.Verdict.Score.MatchedFormats {
		row.MatchedFormats = append(row.MatchedFormats, &pb.GrabMatchedFormat{Name: format.Name, Value: format.Value})
	}
	switch {
	case offer.Media.MovieID > 0:
		row.MatchedMedia = &pb.GrabOffer_MovieId{MovieId: offer.Media.MovieID}
	case offer.Media.SeriesID > 0 && len(offer.Media.EpisodeIDs) > 0:
		row.MatchedMedia = &pb.GrabOffer_Episodes{Episodes: &pb.GrabMatchedEpisodes{
			SeriesId: offer.Media.SeriesID, EpisodeIds: slices.Clone(offer.Media.EpisodeIDs),
		}}
	}
	return row
}
