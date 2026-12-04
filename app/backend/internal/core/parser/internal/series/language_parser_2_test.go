package series

import (
	"testing"
)

func TestAddOriginalLanguageToGermanReleaseWithDlTag(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series.Title.S01E01.German.DL.1080p.BluRay.x264-RlsGrp"},
		{"Series.Title.S01E01.GERMAN.DL.1080P.WEB.H264-RlsGrp"},
		{"Series.Title.2023.S01E01.German.DL.EAC3.1080p.DSNP.WEB.H264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_add_original_language_to_german_release_with_dl_tag", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 2)
			wantContains(f, "Languages", result.Languages, langGerman)
			wantContains(f, "Languages", result.Languages, langOriginal)
		})
	}
}

func TestNotAddOriginalLanguageToGermanReleaseWhenTitleContainsWebDl(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series.Title.2023.S01E01.GERMAN.1080P.WEB-DL.H264-RlsGrp"},
		{"Series.Title.2023.S01E01.GERMAN.1080P.WEB.DL.H264-RlsGrp"},
		{"Series Title 2023 S01E01 GERMAN 1080P WEB DL H264-RlsGrp"},
		{"Series.Title.2023.S01E01.GERMAN.1080P.WEBDL.H264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_not_add_original_language_to_german_release_when_title_contains_web_dl", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 1)
			wantContains(f, "Languages", result.Languages, langGerman)
		})
	}
}

func TestAddOriginalLanguageAndEnglishToGermanReleaseWithMlTag(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series.Title.2023.S01.German.ML.EAC3.1080p.NF.WEB.H264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_add_original_language_and_english_to_german_release_with_ml_tag", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 3)
			wantContains(f, "Languages", result.Languages, langGerman)
			wantContains(f, "Languages", result.Languages, langOriginal)
			wantContains(f, "Languages", result.Languages, langEnglish)
		})
	}
}

func TestParseOriginalTitleFromReleaseName(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series.Title.S01E01.Original.1080P.WEB.H264-RlsGrp"},
		{"Series.Title.S01E01.Orig.1080P.WEB.H264-RlsGrp"},
		{"Series / S1E1-10 of 10 [2023, HEVC, HDR10, Dolby Vision, WEB-DL 2160p] [Hybrid] 3 XX + Original"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_original_title_from_release_name", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 1)
			wantContains(f, "Languages", result.Languages, langOriginal)
		})
	}
}

func TestParseEnglishAndUkranian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Остання серія (Сезон 1) / The Last Series (Season 1) (2024) WEB-DLRip-AVC 2xUkr/Eng | Sub Ukr/Eng"},
		{"Справжня серія (Сезон 1-3) / True Series (Season 1-3) (2014-2019) BDRip-AVC 3xUkr/Eng | Ukr/Eng"},
		{"Серія (Сезон 1-3) / The Series (Seasons 1-3) (2019-2022) BDRip-AVC 4xUkr/Eng | Sub 2xUkr/Eng"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_english_and_ukranian", tc.postTitle, func(f *fixtureCheck) { //nolint:misspell // Keep the upstream fixture text verbatim.
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 2)
			wantContains(f, "Languages", result.Languages, langUkrainian)
			wantContains(f, "Languages", result.Languages, langEnglish)
		})
	}
}

func TestParseTurkishAndUkranian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Серія (Сезон 1, серії 01-26 із 51) / Seri (Season 1, episodes 01-26) (2018) WEBRip-AVC 2Ukr/Tur"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_turkish_and_ukranian", tc.postTitle, func(f *fixtureCheck) { //nolint:misspell // Keep the upstream fixture text verbatim.
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 2)
			wantContains(f, "Languages", result.Languages, langUkrainian)
			wantContains(f, "Languages", result.Languages, langTurkish)
		})
	}
}

func TestParseAzerbaijani(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"series.title.s01e01.2023.[Azerbaijan.Dubbed].1080p.WEB-DLRip.TeeWee"},
		{"Series s02e04 (2023) [Azerbaijani Dubbed] 1080p WEB-DLRip TeeWee"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_azerbaijani", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 1)
			wantContains(f, "Languages", result.Languages, langAzerbaijani)
		})
	}
}

func TestParseUzbek(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"series.title.s01e01.2023.[Uzbekistan.Dubbed].1080p.WEB-DLRip.TeeWee"},
		{"Sweet.Series.S02E08.2023.[Uzbek.Dubbed].1080p.WEB-DLRip.TeeWee"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_uzbek", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "Languages.Count", len(result.Languages), 1)
			wantContains(f, "Languages", result.Languages, langUzbek)
		})
	}
}

func TestParseLanguageUrdu(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Urdu.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_urdu", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langUrdu)
		})
	}
}

func TestParseLanguageRomansh(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2025.S01.Romansh.1080p.WEB-DL.h264-RlsGrp"},
		{"Title.the.Series.2025.S01.Rumantsch.1080p.WEB.DL.h264-RlsGrp"},
		{"Title the Series 2025 S01 Romansch 1080p WEB DL h264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_romansh", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langRomansh)
		})
	}
}

func TestParseLanguageGeorgian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2025.S01.Georgian.1080p.WEB-DL.h264-RlsGrp"},
		{"Title.the.Series.2025.S01.Geo.1080p.WEB-DL.h264-RlsGrp"},
		{"Title.the.Series.2025.S01.KA.1080p.WEB-DL.h264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_georgian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langGeorgian)
		})
	}
}

func TestParseLanguageRussianAndGeorgian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2025.S01.RU-KA.1080p.WEB-DL.h264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_russian_and_georgian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantEquivalent(f, "result", result, []int{langRussian, langGeorgian})
		})
	}
}

func TestParseLanguageIrish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2025.S01.Irish.1080p.WEB-DL.h264-RlsGrp"},
		{"Title.the.Series.2025.S01.Gaeilge.1080p.WEB-DL.h264-RlsGrp"},
		{"Title the Series 2025 S01 Irish 1080p WEB DL h264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_irish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langIrish)
		})
	}
}

func TestParseLanguageEnglishFrenchGermanItalianPortugueseSpanish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"The Boys S02 Eng Fre Ger Ita Por Spa 2160p WEBMux HDR10Plus HDR HEVC DDP SGF"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_english_french_german_italian_portuguese_spanish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantEquivalent(f, "result", result, []int{langEnglish, langFrench, langGerman, langItalian, langPortuguese, langSpanish})
		})
	}
}

func TestParseTitleAndTags(t *testing.T) {
	for _, tc := range []struct {
		postTitle        string
		expectedTags     []string
		expectedTitle    string
		expectedLanguage string
	}{
		{"Name (2020) - S01E20 - [AAC 2.0].testtitle.default.eng.forced.ass", []string{"default", "forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].eng.default.testtitle.forced.ass", []string{"default", "forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].default.eng.testtitle.forced.ass", []string{"default", "forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].testtitle.forced.eng.ass", []string{"forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].eng.forced.testtitle.ass", []string{"forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].forced.eng.testtitle.ass", []string{"forced"}, "testtitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].testtitle.default.fra.forced.ass", []string{"default", "forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].fra.default.testtitle.forced.ass", []string{"default", "forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].default.fra.testtitle.forced.ass", []string{"default", "forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].testtitle.forced.fra.ass", []string{"forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].fra.forced.testtitle.ass", []string{"forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].forced.fra.testtitle.ass", []string{"forced"}, "testtitle", "French"},
		{"Name (2020) - S01E20 - [AAC 2.0].ru-something-else.srt", []string{}, "something-else", "Russian"},
		{"Name (2020) - S01E20 - [AAC 2.0].Full Subtitles.eng.ass", []string{}, "Full Subtitles", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].mytitle - 1.en.ass", []string{}, "mytitle", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].mytitle 1.en.ass", []string{}, "mytitle 1", "English"},
		{"Name (2020) - S01E20 - [AAC 2.0].mytitle.en.ass", []string{}, "mytitle", "English"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_title_and_tags", tc.postTitle, func(f *fixtureCheck) {
			subtitleTitleInfo := parseSubtitleLanguageInformation(f.s, tc.postTitle)
			wantEquivalent(f, "LanguageTags", subtitleTitleInfo.languageTags, tc.expectedTags)
			wantValue(f, "Title", subtitleTitleInfo.title, tc.expectedTitle)
			wantEqual(f, "Language", subtitleTitleInfo.language, languageID(tc.expectedLanguage))
		})
	}
}

func TestNotParseFalseTitle(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Name (2020) - S01E20 - [AAC 2.0].default.forced.ass"},
		{"Name (2020) - S01E20 - [AAC 2.0].default.ass"},
		{"Name (2020) - S01E20 - [AAC 2.0].ass"},
		{"Name (2020) - S01E20 - [AAC 2.0].testtitle.ass"},
	} {
		runFixture(t, "LanguageParserFixture.should_not_parse_false_title", tc.postTitle, func(f *fixtureCheck) {
			subtitleTitleInfo := parseSubtitleLanguageInformation(f.s, tc.postTitle)
			wantEqual(f, "Language", subtitleTitleInfo.language, langUnknown)
			wantEqual(f, "LanguageTags", len(subtitleTitleInfo.languageTags), 0)
			wantEqual(f, "RawTitle", subtitleTitleInfo.rawTitle, (*string)(nil))
		})
	}
}

func TestParseLanguageRegardlessOfCulture(t *testing.T) {
	for _, tc := range []struct {
		postTitle    string
		languageName string
	}{
		{"Title.the.Series.2009.S01E14.ICELANDIC.HDTV.XviD-LOL", "Icelandic"},
		{"Title.the.Series.2009.S01E14.FINNISH.HDTV.XviD-LOL", "Finnish"},
		{"Title.the.Series.2009.S01E14.VIETNAMESE.HDTV.XviD-LOL", "Vietnamese"},
		{"Title.the.Series.2009.S01E14.Italian.HDTV.XviD-LOL", "Italian"},
		{"Title.the.Series.S01.Irish.1080p.WEB-DL.h264-RlsGrp", "Irish"},
		{"Title.the.Series.S01E01.FLEMISH.HDTV.x264-BRiGAND", "Flemish"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_regardless_of_culture", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, languageID(tc.languageName))
		})
	}
}

func TestParseSubtitleLanguageRegardlessOfCulture(t *testing.T) {
	runFixture(t, "LanguageParserFixture.should_parse_subtitle_language_regardless_of_culture", "tr-TR", func(f *fixtureCheck) {
		wantEqual(f, "LanguageParser.ParseSubtitleLanguage(\"Series Title - S01E01 - Pilot.IT.sub\")", parseSubtitleLanguage(f.s, "Series Title - S01E01 - Pilot.IT.sub"), langItalian)
	})
}
