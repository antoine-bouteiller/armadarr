package series

import (
	"testing"
)

func TestReturnTheTitleWhenThereIsNoSeasonOrEpisode(t *testing.T) {
	for _, c := range []struct {
		releaseTitle  string
		expectedTitle string
	}{
		{"[Group] Series Title Curse (BS11 1280x720 x264 AAC)", "Series Title Curse"},
		{"[Group] Series Title Curse (BDRip 1920x1080 x264 FLAC) [ABCD1234]", "Series Title Curse"},
		{"[Group] Series.Title - Curse (BD, 720p)", "Series.Title - Curse"},
		{"Series Title Curse [Bluray.1080p.HEVC.AAC.ITA.FLAC.JAP.Sub.Ita]", "Series Title Curse"},
		{"[Group] Series Title: Curse [Dual Audio 10bit 1080p][HEVC-x265]", "Series Title: Curse"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_return_the_title_when_there_is_no_season_or_episode", c.releaseTitle, func(f *fixtureCheck) {
			result, ok := parseSeasonTitle(f.s, c.releaseTitle)
			wantEqual(f, "parse success", ok, true)
			wantEqual(f, "SeriesTitle", result.SeriesTitle, c.expectedTitle)
			wantEqual(f, "FullSeason", result.FullSeason, true)
			wantEqual(f, "IsSeasonTitle", result.IsSeasonTitle, true)
			wantEqual(f, "SeasonNumbers", len(result.SeasonNumbers), 0)
			wantEqual(f, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(f, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
		})
	}
}

func TestPopulateTheFieldsTheDecisionEngineReads(t *testing.T) {
	for _, c := range []struct {
		releaseTitle string
	}{
		{"[Group] Series Title Curse (BD 1280x720 x264 AAC)"},
		{"[Group] Series Title: Curse [Dual Audio 10bit 1080p][HEVC-x265]"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_populate_the_fields_the_decision_engine_reads", c.releaseTitle, func(f *fixtureCheck) {
			result, ok := parseSeasonTitle(f.s, c.releaseTitle)
			wantEqual(f, "parse success", ok, true)
			wantEqual(f, "Quality", result.Quality.Quality.Name != "", true)
			wantEqual(f, "Quality.Quality", result.Quality.Quality.Name != "", true)
			wantEqual(f, "Languages", len(result.Languages) > 0, true)
		})
	}
}

func TestNotReturnATitleWhenStrippingLeavesMetadata(t *testing.T) {
	for _, c := range []struct {
		releaseTitle string
	}{
		{"[Group][Series Title: Curse][BDRip][1080P_x265(10bit)-FLAC][ALL]"},
		{"[Group][Series Title Curse][1080p][x264]"},
		{"[Group] Series Title Curse () (1080p)"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_not_return_a_title_when_stripping_leaves_metadata", c.releaseTitle, func(f *fixtureCheck) {
			_, ok := parseSeasonTitle(f.s, c.releaseTitle)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestNotReturnATitleForAnExtra(t *testing.T) {
	for _, c := range []struct {
		releaseTitle string
	}{
		{"[Group] Series Title Curse (OVA)"},
		{"[Group] Series Title Curse [OVA]"},
		{"[Group] Series Title Curse (Special)"},
		{"[Group] Series Title Curse (NCOP)"},
		{"[Group] Series Title Curse (NCED)"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_not_return_a_title_for_an_extra", c.releaseTitle, func(f *fixtureCheck) {
			_, ok := parseSeasonTitle(f.s, c.releaseTitle)
			wantEqual(f, "parse success", ok, false)
		})
	}
}

func TestNotFlagAReleaseTheRegexesCanParse(t *testing.T) {
	for _, c := range []struct {
		releaseTitle string
	}{
		{"Series Title S02E05 1080p WEB-DL"},
		{"[Group] Series Title - 05 (1080p)"},
		{"Series Title S02 1080p WEB-DL"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_not_flag_a_release_the_regexes_can_parse", c.releaseTitle, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(releaseTitle).IsSeasonTitle", fixtureTitle(f, c.releaseTitle).IsSeasonTitle, false)
		})
	}
}

func TestLeaveParseTitleRejectingWhatItRejectsToday(t *testing.T) {
	for _, c := range []struct {
		releaseTitle string
	}{
		{"THIS SHOULD NEVER PARSE"},
		{"Vrq6e1Aba3U amCjuEgV5R2QvdsLEGYF3YQAQkw8"},
		{"[Group] Series Title Curse (BS11 1280x720 x264 AAC)"},
	} {
		runFixture(t, "SeasonTitleParserFixture.should_leave_parse_title_rejecting_what_it_rejects_today", c.releaseTitle, func(f *fixtureCheck) {
			_, ok := ParseTitle(f.s, c.releaseTitle)
			wantEqual(f, "parse success", ok, false)
		})
	}
}
