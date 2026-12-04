package movie

import (
	"testing"
)

func TestParsesLanguageHebrew(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_hebrew", []string{
		"Movie.Title.1994.Hebrew.1080p.XviD-LOL",
		"Movie.Title.1994.1080p.BluRay.HebDubbed.Also.English.x264-P2P",
	}, assertMovieLanguages(true, 0, 23))
}

func TestParsesLanguageLithuanian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_lithuanian", []string{
		"Movie.Title.1994.AC3.LT.EN-CNN",
	}, assertMovieLanguages(true, 0, 24))
}

func TestParsesLanguageCzech(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_czech", []string{
		"Movie.Title.1994.CZ.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 25))
}

func TestParsesLanguageArabic(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_arabic", []string{
		"Movie.Title.2019.ARABIC.WEBRip.x264-VXT",
	}, assertMovieLanguages(false, 0, 31))
}

func TestParsesLanguageUkrainian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_ukrainian", []string{
		"Movie.Title [1989, BDRip] MVO + DVO + UKR (MVO) + Sub",
		"Movie.Title (2006) BDRemux 1080p 2xUkr | Sub Ukr",
		"Movie.Title [1984, BDRip 720p] MVO + MVO + Dub + AVO + 3xUkr",
		"Movie.Title.2019.UKRAINIAN.WEBRip.x264-VXT",
	}, assertMovieLanguages(true, 0, 32))
}

func TestParsesLanguageUkrainianMulti(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_ukrainian_multi", []string{
		"Movie.Title [1937, BDRip 1080p] Dub UKR/Eng + Sub rus",
		"Movie.Title.[2003.BDRemux.1080p].Dub.MVO.(2xUkr/Fra).Sub.(Rus/Fra)",
	}, assertMovieLanguages(true, 0, 32))
}

func TestParsesLanguagePersian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_persian", []string{
		"Movie.Title.2019.PERSIAN.WEBRip.x264-VXT",
	}, assertMovieLanguages(false, 0, 33))
}

func TestParsesLanguageBengali(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_bengali", []string{
		"Movie.Title.2019.BENGALI.WEBRip.x264-VXT",
	}, assertMovieLanguages(false, 0, 34))
}

func TestParsesLanguageTelugu(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_telugu", []string{
		"Movie Title (2018) Telugu DVDScr X264 AAC 700 MB",
		"Movie.Title.2022.Tel.WEBRip.x264-VXT",
		"Movie Title (2019) Proper HDRip - 720p - x264 - HQ Line Auds - [Telugu + Tamil + Hindi + English] - 1.1GB",
	}, assertMovieLanguages(false, 0, 45))
}

func TestParsesLanguageSlovak(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_slovak", []string{
		"Movie.Title.1994.HDTV.x264.SK-iCZi",
		"Movie.Title.2019.1080p.HDTV.x265.iNTERNAL.SK-iCZi",
		"Movie.Title.2018.SLOVAK.DUAL.2160p.UHD.BluRay.x265-iCZi",
		"Movie.Title.1990.SLOVAK.HDTV.x264-iCZi",
	}, assertMovieLanguages(false, 0, 35))
}

func TestParsesLanguageLatvian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_latvian", []string{
		"Movie.Title.2022.LV.WEBRip.XviD-LOL",
		"Movie.Title.2022.lv.WEBRip.XviD-LOL",
		"Movie.Title.2022.LATVIAN.WEBRip.XviD-LOL",
		"Movie.Title.2022.Latvian.WEBRip.XviD-LOL",
		"Movie.Title.2022.1080p.WEB-DL.DDP5.1.Atmos.H.264.Lat.Eng",
		"Movie.Title.2022.1080p.WEB-DL.LAV.RUS-NPPK",
	}, assertMovieLanguages(false, 0, 36))
}

func TestParsesLanguageSpanishLatino(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_spanish_latino", []string{
		"Movie.Title.2019.720p_Eng-Spa(Latino)_MovieClubMx",
		"Movie.Title.1.WEB-DL.720p.Complete.Latino.YG",
		"Movie.Title.1080p.WEB.H264.Latino.YG",
		"Movie Title latino",
		"Movie Title (Temporada 11 Completa) Audio Dual Ingles/Latino 1920x1080",
		"Movie title 7x4 audio latino",
	}, assertParsedLanguages(true, 37))
}

func TestParsesLanguageCatalan(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_catalan", []string{
		"Movie.Title.1994.Catalan.1080p.XviD-LOL",
		"Movie.Title.2024.Catalán.1080p.XviD-LOL",
		"Movie.Title.(2024).(Catala.Spanish.Subs).WEBRip.1080p.x264-EAC3",
		"Movie.Title.(2024).(Spanish.Catala.English.Subs).BDRip.1080p.x264-EAC3",
		"Movie Title [2024] [BDrip 1080p-x264-AC3 5.1 català-español-english+sub]",
	}, assertMovieLanguages(true, 0, 38))
}

func TestParsesLanguageMalayalam(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_malayalam", []string{
		"Movie Title (2024) Malayalam BRRip 1080p x264 DTS 5.1 E-subs-MBRHDRG",
		"Movie.Title.2024.Malayalam.1080p.AMZN.WEB-DL.DD+5.1.H.264-Shadow.BonsaiHD",
		"Movie.Title.2024.2160p.Malayalam.WEB-DL.H.265.SDR.DDP5.1-NbT",
	}, assertParsedLanguages(false, 48))
}

func TestParsesLanguageKannada(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_kannada", []string{
		"Movie Title (2024) Kannada 1080p HD AVC MP4 x264 .9.8GB TEAMTR",
		"Movie.Title.2024.Kannada.1080p.AMZN.WEB-DL.DD+2.0.x264-Telly",
	}, assertParsedLanguages(false, 49))
}

func TestParsesLanguageAlbanian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_albanian", []string{
		"Movie Title (2024) Albanian 1080p HD AVC MP4 x264 .9.8GB TEAMTR",
		"Movie.Title.2024.Albanian.1080p.AMZN.WEB-DL.DD+2.0.x264-Telly",
	}, assertParsedLanguages(false, 50))
}

func TestParsesLanguageAfrikaans(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_afrikaans", []string{
		"Movie Title (2024) Afrikaans 1080p HD AVC MP4 x264 .9.8GB TEAMTR",
		"Movie.Title.2024.Afrikaans.1080p.AMZN.WEB-DL.DD+2.0.x264-Telly",
	}, assertParsedLanguages(false, 51))
}

func TestParsesLanguageMarathi(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_marathi", []string{
		"Movie Title 2015 Marathi 1080p WebRip x264 AC3 5.1 ESubs [TMB]",
		"Movie.Title.(2018).720p.CensorRip.Marathi.x264.AAC.-.LHDm@Telly",
	}, assertParsedLanguages(false, 52))
}

func TestParsesLanguageTagalog(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_tagalog", []string{
		"Movie Title 2024 1080p Tagalog WEB-DL HEVC x265 BONE",
		"Movie.Title.2022.720p.Tagalog.WEB-DL.AAC.x264-Mkvking",
	}, assertParsedLanguages(false, 53))
}

func TestParsesLanguageUrdu(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_urdu", []string{
		"Movie Title 2024 1080p Urdu WEB-DL HEVC x265 BONE",
		"Movie.Title.2022.720p.Urdu.WEB-DL.AAC.x264-Mkvking",
	}, assertParsedLanguages(false, 54))
}

func TestParsesLanguageRomansh(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_romansh", []string{
		"The.Movie.Name.2016.Romansh.WEB-DL.h264-RlsGrp",
		"The.Movie.Name.2016.Rumantsch.WEB.DL.h264-RlsGrp",
		"The Movie Name 2016 Romansch WEB DL h264-RlsGrp",
	}, assertParsedLanguages(false, 55))
}

func TestParsesLanguageMongolian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_mongolian", []string{
		"Movie.Title.2025.Mongolian.WEB-DL.h264",
		"Movie.Title.2025.Khalkha.WEB-DL.h264",
	}, assertParsedLanguages(false, 56))
}

func TestParsesLanguageGeorgian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_georgian", []string{
		"Movie.Title.1994.Georgian.WEB-DL.h264",
		"Movie.Title.2016.Geo.WEB-DL.h264",
		"Movie.Title.2016.KA.WEB-DL.h264",
		"Movie.Title.2016.RU-KA.WEB-DL.h264",
	}, assertParsedLanguages(false, 57))
}

func TestParsesLanguageIrish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_irish", []string{
		"Movie.Title.2016.Irish.WEB-DL.h264",
		"Movie.Title.2016.Gaeilge.WEB-DL.h264",
		"Movie.Title.2016.EN-Irish.WEB-DL.h264",
	}, assertParsedLanguages(false, 58))
}

func TestAddsOriginalLanguageToGermanReleaseWithDlTag(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_add_original_language_to_german_release_with_dl_tag", []string{
		"The.Movie.Name.2016.German.DTS.DL.720p.BluRay.x264-RlsGrp",
	}, assertMovieLanguages(false, 2, 4, -2))
}

func TestNotAddOriginalLanguageToGermanReleaseWhenTitleContainsWebDl(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_not_add_original_language_to_german_release_when_title_contains_web_dl", []string{
		"The.Movie.Name.2016.GERMAN.WEB-DL.h264-RlsGrp",
		"The.Movie.Name.2016.GERMAN.WEB.DL.h264-RlsGrp",
		"The Movie Name 2016 GERMAN WEB DL h264-RlsGrp",
		"The.Movie.Name.2016.GERMAN.WEBDL.h264-RlsGrp",
	}, assertMovieLanguages(false, 1, 4))
}

func TestParsesOriginalTitleFromReleaseName(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_original_title_from_release_name", []string{
		"Movie.Title.2025.Original.1080P.WEB.H264-RlsGrp",
		"Movie.Title.2025.Orig.1080P.WEB.H264-RlsGrp",
		"Movie Title 2025 [HEVC, HDR10, Dolby Vision, WEB-DL 2160p] [Hybrid] 3 XX + Original",
	}, assertMovieLanguages(false, 1, -2))
}

func TestAddsOriginalLanguageAndEnglishToGermanReleaseWithMlTag(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_add_original_language_and_english_to_german_release_with_ml_tag", []string{
		"The.Movie.Name.2023.German.ML.EAC3.720p.NF.WEB.H264-RlsGrp",
	}, assertMovieLanguages(false, 3, 4, -2, 1))
}
