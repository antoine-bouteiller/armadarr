package series

import (
	"testing"
)

func TestParseMiniSeriesEpisode(t *testing.T) {
	for _, tc := range []struct {
		postTitle     string
		title         string
		episodeNumber int
	}{
		{"The.Big.Series.Leader.Part.2.DSR.XviD-SYS", "The Big Series Leader", 2},
		{"kill-roy-was-here-e07-720p", "kill-roy-was-here", 7},
		{"Series and Show 2012 Part 1 REPACK 720p HDTV x264 2HD", "Series and Show 2012", 1},
		{"Series Show.2016.E04.Power.720p.WEB-DL.DD5.1.H.264-MARS", "Series Show 2016", 4},
	} {
		runFixture(t, "MiniSeriesEpisodeParserFixture.should_parse_mini_series_episode", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 1)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{1})
			wantFirst(check, "EpisodeNumbers.First()", result.EpisodeNumbers, tc.episodeNumber)
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, false)
		})
	}
}

func TestParseKoreanSeriesEpisode(t *testing.T) {
	for _, tc := range []struct {
		postTitle     string
		title         string
		episodeNumber int
		airdate       string
	}{
		{"It's a Series Title.E56.190121.720p-NEXT.mp4", "It's a Series Title", 56, "2019-01-21"},
		{"My Only Series Title.E37.190120.1080p-NEXT.mp4", "My Only Series Title", 37, "2019-01-20"},
		{"Series.E191.190121.720p-NEXT.mp4", "Series", 191, "2019-01-21"},
		{"The Series Title Challenge.E932.190120.720p-NEXT.mp4", "The Series Title Challenge", 932, "2019-01-20"},
		{"백번의 추억.E12.251019.1080p-F1RST", "백번의 추억", 12, "2025-01-19"},
		{"나는 SOLO <나는 솔로>.E223.251015.1080p-F1RST", "나는 SOLO 나는 솔로", 223, "2025-10-15"},
		{"나는 SOLO 그 후, 사랑은 계속된다(나솔사계).E135.251016.1080p-F1RST", "나는 SOLO 그 후, 사랑은 계속된다(나솔사계)", 135, "2025-10-16"},
	} {
		runFixture(t, "MiniSeriesEpisodeParserFixture.should_parse_korean_series_episode", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 1)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{1})
			wantFirst(check, "EpisodeNumbers.First()", result.EpisodeNumbers, tc.episodeNumber)
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, false)
		})
	}
}
