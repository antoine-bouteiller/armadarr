package series

import (
	"fmt"
	"strings"
	"testing"
)

func TestBePossibleSceneSeasonSpecialForE00InARegularSeason(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_be_possible_scene_season_special_for_e00_in_a_regular_season", "SeasonNumbers = [2], EpisodeNumbers = [0]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeasonNumbers: []int{2}, EpisodeNumbers: []int{0}}
		wantEqual(f, "IsPossibleSceneSeasonSpecial", parsedEpisodeInfo.isPossibleSceneSeasonSpecial(), true)
	})
}

func TestNotBePossibleSceneSeasonSpecialInSeasonZero(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_not_be_possible_scene_season_special_in_season_zero", "SeasonNumbers = [0], EpisodeNumbers = [0]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeasonNumbers: []int{0}, EpisodeNumbers: []int{0}}
		wantEqual(f, "IsPossibleSceneSeasonSpecial", parsedEpisodeInfo.isPossibleSceneSeasonSpecial(), false)
	})
}

func TestNotBePossibleSceneSeasonSpecialWithoutASeason(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_not_be_possible_scene_season_special_without_a_season", "SeasonNumbers = [], EpisodeNumbers = [0]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeasonNumbers: []int{}, EpisodeNumbers: []int{0}}
		wantEqual(f, "IsPossibleSceneSeasonSpecial", parsedEpisodeInfo.isPossibleSceneSeasonSpecial(), false)
	})
}

func TestNotBePossibleSpecialEpisodeWithoutASeasonOrSeriesTitle(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_not_be_possible_special_episode_without_a_season_or_series_title", "SeriesTitle = \"\", SeasonNumbers = [], EpisodeNumbers = [7]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeriesTitle: "", SeasonNumbers: []int{}, EpisodeNumbers: []int{7}}
		wantEqual(f, "IsPossibleSpecialEpisode", parsedEpisodeInfo.isPossibleSpecialEpisode(), false)
	})
}

func TestBePossibleSpecialEpisodeInSeasonZeroWithoutSeriesTitle(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_be_possible_special_episode_in_season_zero_without_series_title", "SeriesTitle = \"\", SeasonNumbers = [0], EpisodeNumbers = [7]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeriesTitle: "", SeasonNumbers: []int{0}, EpisodeNumbers: []int{7}}
		wantEqual(f, "IsPossibleSpecialEpisode", parsedEpisodeInfo.isPossibleSpecialEpisode(), true)
	})
}

func TestFormatFullSeason(t *testing.T) {
	for _, tc := range []struct {
		seasonNumbers []int
		expected      string
	}{
		{[]int{1, 2, 3}, "Seasons 01-03"},
		{[]int{1, 3, 5}, "Seasons 01, 03, 05"},
		{[]int{2}, "Season 02"},
		{[]int{}, "[Unknown Season]"},
	} {
		runFixture(t, "ParsedEpisodeInfoFixture.should_format_full_season", fmt.Sprint(tc.seasonNumbers), func(f *fixtureCheck) {
			parsedEpisodeInfo := Info{SeriesTitle: "Series Title", SeasonNumbers: tc.seasonNumbers, FullSeason: true}
			wantEqual(f, "ToString()", strings.Contains(parsedEpisodeInfo.String(), tc.expected), true)
		})
	}
}

func TestGetReleaseType(t *testing.T) {
	for _, tc := range []struct {
		title    string
		expected int
	}{
		{"Series.Title.S01-S03.1080p.BluRay.x264-RlsGrp", releaseMultiSeasonPack},
		{"Series.Title.S01.1080p.BluRay.x264-RlsGrp", releaseSeasonPack},
		{"Series.Title.S01E01-E02.1080p.BluRay.x264-RlsGrp", releaseMultiEpisode},
		{"Series.Title.S01E01.1080p.BluRay.x264-RlsGrp", releaseSingleEpisode},
	} {
		runFixture(t, "ParsedEpisodeInfoFixture.should_get_release_type", tc.title, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(title).ReleaseType", fixtureTitle(f, tc.title).releaseType(), tc.expected)
		})
	}
}

func TestFormatEpisodeWithFirstSeason(t *testing.T) {
	runFixture(t, "ParsedEpisodeInfoFixture.should_format_episode_with_first_season", "SeriesTitle = \"Series Title\", SeasonNumbers = [2], EpisodeNumbers = [5, 6]", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeriesTitle: "Series Title", SeasonNumbers: []int{2}, EpisodeNumbers: []int{5, 6}}
		wantEqual(f, "ToString()", strings.Contains(parsedEpisodeInfo.String(), "S02E05-06"), true)
	})
}
