package series

import (
	"testing"
)

func TestParseSeriesName(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		title     string
	}{
		{"Series Title - 4x05 - Title", "seriestitle"},
		{"Series & Title - 4x05 - Title", "seriestitle"},
		{"Bad Format", "badformat"},
		{"Mad Series - Season 1 [Bluray720p]", "madseries"},
		{"Mad Series - Season 1 [Bluray1080p]", "madseries"},
		{"The Daily Series -", "thedailyseries"},
		{"The Series Bros. (2006)", "theseriesbros2006"},
		{"Series (2011)", "series2011"},
		{"Series Time S02 720p HDTV x264 CRON", "seriestime"},
		{"Series Title 0", "seriestitle0"},
		{"Series of the Day", "seriesday"},
		{"Series of the Day 2", "seriesday2"},
		{"[ www.Torrenting.com ] - Series.S03E14.720p.HDTV.X264-DIMENSION", "series"},
		{"www.Torrenting.com - Series.S03E14.720p.HDTV.X264-DIMENSION", "series"},
		{"Series S02E09 HDTV x264-2HD [eztv]-[rarbg.com]", "series"},
		{"Series.911.S01.DVDRip.DD2.0.x264-DEEP", "series 911"},
		{"www.Torrenting.org - Series.S03E14.720p.HDTV.X264-DIMENSION", "series"},
	} {
		runFixture(t, "ParserFixture.should_parse_series_name", tc.postTitle, func(f *fixtureCheck) {
			result := cleanTitle(f.s, parseSeriesName(f.s, tc.postTitle))
			wantEqual(f, "result", result, cleanTitle(f.s, tc.title))
		})
	}
}

func TestParseSeriesTitleInfo(t *testing.T) {
	for _, tc := range []struct {
		postTitle        string
		titleWithoutYear string
		year             int
	}{
		{"Series S03E14 720p HDTV X264-DIMENSION", "Series", 0},
		{"Series.S03E14.720p.HDTV.X264-DIMENSION", "Series", 0},
		{"Series-S03E14-720p-HDTV-X264-DIMENSION", "Series", 0},
		{"Series_S03E14_720p_HDTV_X264-DIMENSION", "Series", 0},
		{"Series 2022 S03E14 720p HDTV X264-DIMENSION", "Series", 2022},
		{"Series (2022) S03E14 720p HDTV X264-DIMENSION", "Series", 2022},
		{"Series.2022.S03E14.720p.HDTV.X264-DIMENSION", "Series", 2022},
		{"Series-2022-S03E14-720p-HDTV-X264-DIMENSION", "Series", 2022},
		{"Series_2022_S03E14_720p_HDTV_X264-DIMENSION", "Series", 2022},
		{"1234 S03E14 720p HDTV X264-DIMENSION", "1234", 0},
		{"1234.S03E14.720p.HDTV.X264-DIMENSION", "1234", 0},
		{"1234-S03E14-720p-HDTV-X264-DIMENSION", "1234", 0},
		{"1234_S03E14_720p_HDTV_X264-DIMENSION", "1234", 0},
		{"1234 2022 S03E14 720p HDTV X264-DIMENSION", "1234", 2022},
		{"1234 (2022) S03E14 720p HDTV X264-DIMENSION", "1234", 2022},
		{"1234.2022.S03E14.720p.HDTV.X264-DIMENSION", "1234", 2022},
		{"1234-2022-S03E14-720p-HDTV-X264-DIMENSION", "1234", 2022},
		{"1234_2022_S03E14_720p_HDTV_X264-DIMENSION", "1234", 2022},
	} {
		runFixture(t, "ParserFixture.should_parse_series_title_info", tc.postTitle, func(f *fixtureCheck) {
			seriesTitleInfo := fixtureTitle(f, tc.postTitle).SeriesTitleInfo
			wantEqual(f, "seriesTitleInfo.TitleWithoutYear", seriesTitleInfo.TitleWithoutYear, tc.titleWithoutYear)
			wantEqual(f, "seriesTitleInfo.Year", seriesTitleInfo.Year, tc.year)
		})
	}
}

func TestRemoveAccentsFromTitle(t *testing.T) {
	title := "Seriàes"
	runFixture(t, "ParserFixture.should_remove_accents_from_title", title, func(f *fixtureCheck) {
		wantEqual(f, "title.CleanSeriesTitle()", cleanTitle(f.s, title), "seriaes")
	})
}

func TestCleanUpInvalidPathCharacters(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Sonar TV - Series Title : 02 Road From Code [S04].mp4"},
	} {
		runFixture(t, "ParserFixture.should_clean_up_invalid_path_characters", tc.postTitle, func(f *fixtureCheck) {
			ParseTitle(f.s, tc.postTitle)
		})
	}
}

func TestRemoveRequestInfoFromTitle(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		title     string
	}{
		{"[scnzbefnet][509103] 2.Developers.Series.S03E18.720p.HDTV.X264-DIMENSION", "2 Developers Series"},
	} {
		runFixture(t, "ParserFixture.should_remove_request_info_from_title", tc.postTitle, func(f *fixtureCheck) {
			wantEqual(f, "Parser.Parser.ParseTitle(postTitle).SeriesTitle", fixtureTitle(f, tc.postTitle).SeriesTitle, tc.title)
		})
	}
}

func TestParseQualityFromExtension(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Series.S01E02.Chained.Title.mkv"},
		{"Show - S01E01 - Title.avi"},
	} {
		runFixture(t, "ParserFixture.should_parse_quality_from_extension", tc.title, func(f *fixtureCheck) {
			quality := fixtureTitle(f, tc.title).Quality
			wantEqual(f, "Quality is known", quality.Quality != qualityUnknown, true)
			wantEqual(f, "SourceDetectionSource", quality.sourceDetection, detectionExtension)
			wantEqual(f, "ResolutionDetectionSource", quality.resolutionDetection, detectionExtension)
		})
	}
}

func TestParseReleasetitle(t *testing.T) {
	for _, tc := range []struct {
		path         string
		releaseTitle string
	}{
		{"Series.S01E02.Chained.Title.mkv", "Series.S01E02.Chained.Title"},
	} {
		runFixture(t, "ParserFixture.should_parse_releasetitle", tc.path, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.path)
			wantEqual(f, "ReleaseTitle", result.ReleaseTitle, tc.releaseTitle)
		})
	}
}

func TestParseMultipleSeriesTitles(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		titles    []string
	}{
		{"Босх: Спадок (S2E1) / Series: Legacy (S2E1) (2023) WEB-DL 1080p Ukr/Eng | sub Eng", []string{"Босх: Спадок", "Series: Legacy"}},
		{"Босх: Спадок / Series: Legacy / S2E1-4 of 10 (2023) WEB-DL 1080p Ukr/Eng | sub Eng", []string{"Босх: Спадок", "Series: Legacy"}},
		{"Босх: Спадок AKA Series: Legacy S02 1080p NF WEB-DL Dual- Audio DD+ 5.1 Atmos H.264-APEX", []string{"Босх: Спадок", "Series: Legacy"}},
		{"Босх.Спадок.AKA.Series.Legacy.S02.1080p.NF.WEB-DL.DUAL.DDP5.1.Atmos.H.264-APEX", []string{"Босх Спадок", "Series Legacy"}},
		{"[Judas] Series E (Series J) (Season 04) [1080p][HEVC x265 10bit][Dual-Audio][Multi-Subs] (Batch)", []string{"Series E", "Series J"}},
		{"Serie / Series [S01E02] [MULTI] [1080p] [HMAX] [WEB-DL] [H.264] [DDP5.1.Atmos-K83] [Lektor i Napisy PL]", []string{"Serie", "Series"}},
	} {
		runFixture(t, "ParserFixture.should_parse_multiple_series_titles", tc.postTitle, func(f *fixtureCheck) {
			seriesTitleInfo := fixtureTitle(f, tc.postTitle).SeriesTitleInfo
			wantEquivalent(f, "seriesTitleInfo.AllTitles", seriesTitleInfo.AllTitles, tc.titles)
		})
	}
}

func TestParseLanguageAfterParsingTitle(t *testing.T) {
	for _, tc := range []struct {
		postTitle        string
		expectedLanguage string
	}{
		{"[Reza] Series in Russian - S01E08 [WEBRip 1080p HEVC AAC] (Dual Audio) (Tokidoki Bosotto Russiago de Dereru Tonari no Alya-san)", "Unknown"},
	} {
		runFixture(t, "ParserFixture.should_parse_language_after_parsing_title", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 1)
			wantContains(f, "Languages", result.Languages, languageID(tc.expectedLanguage))
		})
	}
}
