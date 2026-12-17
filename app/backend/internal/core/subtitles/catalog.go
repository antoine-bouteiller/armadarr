package subtitles

import (
	"context"
	"fmt"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
)

type titleID struct {
	Kind library.MediaKind
	ID   int32
}

func (id titleID) scope() string { return fmt.Sprintf("%s/%d", id.Kind, id.ID) }

type titleState struct {
	titleID
	title     library.Title
	languages library.Languages
	videos    []video
}

type video struct {
	file      *library.MediaFile
	episodeID int32
	query     providers.Query
	missing   []Want
}

func (s *Service) title(ctx context.Context, id titleID) (titleState, error) {
	return s.readTitle(ctx, id, 0)
}

// A file-scoped read is for search and rechecks only. Reconciliation needs the entire title.
func (s *Service) readTitle(ctx context.Context, id titleID, mediaID int32) (titleState, error) {
	state := titleState{titleID: id}
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return state, err
	}
	state.languages = languages
	switch {
	case id.Kind == library.MediaMovie:
		movie, err := s.catalog.GetMovie(ctx, id.ID)
		if err != nil {
			return state, err
		}
		state.title = movie.Title
		if movie.File != nil {
			state.videos = []video{{file: movie.File, query: providers.Query{MediaKind: providers.Movie}}}
		}
	case mediaID != 0:
		episode, err := s.catalog.GetSubtitleEpisode(ctx, id.ID, mediaID)
		if err != nil {
			return state, err
		}
		state.title = episode.Title
		if episode.File != nil {
			state.videos = []video{episodeVideo(episode.File, episode.EpisodeID, episode.TVDBID, episode.SeasonNumber, episode.EpisodeNumber)}
		}
	default:
		series, err := s.catalog.GetSeries(ctx, id.ID)
		if err != nil {
			return state, err
		}
		state.title = series.Title
		links := make(map[int32]int)
		for _, season := range series.Seasons {
			for _, episode := range season.Episodes {
				if episode.File != nil {
					links[episode.File.ID]++
				}
			}
		}
		for _, season := range series.Seasons {
			for _, episode := range season.Episodes {
				if episode.File == nil || links[episode.File.ID] != 1 {
					continue
				}
				state.videos = append(state.videos, episodeVideo(episode.File, episode.ID, series.TVDBID, season.Number, episode.Number))
			}
		}
	}
	now := s.now()
	for i := range state.videos {
		item := &state.videos[i]
		file := item.file
		item.query.Title = state.title.Title
		item.query.TMDBID = state.title.TMDBID
		if state.title.IMDbID != nil {
			item.query.IMDbID = *state.title.IMDbID
		}
		if state.title.Year != nil {
			item.query.Year = int(*state.title.Year)
		}
		if file.SceneName != nil {
			item.query.SceneName = *file.SceneName
		}
		if file.Snapshot != nil {
			item.missing = Missing(Wanted(languages, state.title.OriginalLanguage, file.AddedAt, now), file.Snapshot, file.Subtitles)
		}
	}
	return state, nil
}

func episodeVideo(file *library.MediaFile, episodeID, tvdbID, season, number int32) video {
	return video{
		file: file, episodeID: episodeID,
		query: providers.Query{MediaKind: providers.Episode, TVDBID: tvdbID, Season: int(season), Episode: int(number)},
	}
}
