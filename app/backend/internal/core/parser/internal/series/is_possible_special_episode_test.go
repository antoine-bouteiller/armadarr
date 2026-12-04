package series

import (
	"testing"
)

func TestNotTreatFilesWithoutASeriesTitleAsASpecial(t *testing.T) {
	runFixture(t, "IsPossibleSpecialEpisodeFixture.should_not_treat_files_without_a_series_title_as_a_special", " EpisodeNumbers = [7],, SeasonNumbers = [1],, SeriesTitle = \"\"", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{EpisodeNumbers: []int{7}, SeasonNumbers: []int{1}, SeriesTitle: ""}
		wantEqual(f, "IsPossibleSpecialEpisode", parsedEpisodeInfo.isPossibleSpecialEpisode(), false)
	})
}

func TestReturnTrueWhenEpisodeNumbersIsEmpty(t *testing.T) {
	runFixture(t, "IsPossibleSpecialEpisodeFixture.should_return_true_when_episode_numbers_is_empty", " SeasonNumbers = [1],, SeriesTitle = \"\"", func(f *fixtureCheck) {
		parsedEpisodeInfo := Info{SeasonNumbers: []int{1}, SeriesTitle: ""}
		wantEqual(f, "IsPossibleSpecialEpisode", parsedEpisodeInfo.isPossibleSpecialEpisode(), true)
	})
}

func TestIsPossibleSpecialEpisodeShouldBeTrue(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Title.the.Series.S02.Special-Inside.Chesters.Mill.HDTV.x264-BAJSKORV"},
		{"Title.the.Series.S02.Special-Inside.Chesters.Mill.720p.HDTV.x264-BAJSKORV"},
		{"Title.the.Series.S05.Special.HDTV.x264-2HD"},
	} {
		runFixture(t, "IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_true", tc.title, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(title).IsPossibleSpecialEpisode", fixtureTitle(f, tc.title).isPossibleSpecialEpisode(), true)
		})
	}
}

func TestIsPossibleSpecialEpisodeShouldBeTrueIfE00Special(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Title.the.Series.S11E00.A.Christmas.Carol.Special.720p.HDTV-FieldOfView"},
	} {
		runFixture(t, "IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_true_if_e00_special", tc.title, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(title).IsPossibleSpecialEpisode", fixtureTitle(f, tc.title).isPossibleSpecialEpisode(), true)
		})
	}
}

func TestIsPossibleSpecialEpisodeShouldBeFalseForSpecialInTitle(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Big.Special.Show.S05.HDTV.x264-2HD"},
	} {
		runFixture(t, "IsPossibleSpecialEpisodeFixture.IsPossibleSpecialEpisode_should_be_false_for_Special_in_title", tc.title, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(title).IsPossibleSpecialEpisode", fixtureTitle(f, tc.title).isPossibleSpecialEpisode(), false)
		})
	}
}
