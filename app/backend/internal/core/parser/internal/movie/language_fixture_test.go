package movie

import (
	"testing"
)

func TestParsesLanguageEnglish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_english", []string{
		"Movie.Title.1994.English.1080p.XviD-LOL",
		"Movie Title 1994 Eng 1080p XviD-GROUP",
		"Movie Title 1994 EN 1080p XviD-GROUP",
	}, assertMovieLanguages(true, 0, 1))
}

func TestParsesLanguageUnknown(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_unknown", []string{
		"The Danish Movie 2015",
		"Movie.Title.2018.2160p.WEBRip.x265.10bit.HDR.DD5.1-GASMASK",
		"Movie.Title.2010.720p.BluRay.x264.-[YTS.LT]",
		"Movie.Title.2010.SUBFRENCH.1080p.WEB.x264-GROUP",
		"Movie.Title.2010.En.1080p.WEB.x264-GROUP",
		"The.Irishman.2019.1080p.WEB.x264-GROUP",
	}, assertMovieLanguages(true, 0, 0))
}

func TestParsesLanguageFrench(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_french", []string{
		"Movie.Title.1994.French.1080p.XviD-LOL",
		"Movie Title : Other Title 2011 AVC.1080p.Blu-ray HD.VOSTFR.VFF",
		"Movie Title - Other Title 2011 Bluray 4k HDR HEVC AC3 VFF",
		"Movie Title  2019 AVC.1080p.Blu-ray Remux HD.VOSTFR.VFF",
		"Movie Title  : Other Title 2010 x264.720p.Blu-ray Rip HD.VOSTFR.VFF. ONLY",
		"Movie Title  2019 HEVC.2160p.Blu-ray 4K.VOSTFR.VFF. JATO",
		"Movie.Title.1956.MULTi.VF.Bluray.1080p.REMUX.AC3.x264",
		"Movie.Title.2016.ENG-ITA-FRA.AAC.1080p.WebDL.x264",
		"Movie Title 2016 (BDrip 1080p ENG-ITA-FRA) Multisub x264",
		"Movie.Title.2016.ENG-ITA-FRE.AAC.1080p.WebDL.x264",
		"Movie Title 2016 (BDrip 1080p ENG-ITA-FRE) Multisub x264",
	}, assertMovieLanguages(true, 0, 2))
}

func TestParsesLanguageFrenchEnglish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_french_english", []string{
		"Movie 1990 1080p Eng Fra [mkvonly]",
		"Movie Directory 25 Anniversary 1990 Eng Fre Multi Subs 720p [H264 mp4]",
		"Foreign-Words-Here-Movie-(1990)-[DVDRip]-H264-Fra-Ac3-2-0-Eng-5-1",
	}, assertMovieLanguages(true, 0, 2, 1))
}

func TestParsesLanguageSpanish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_spanish", []string{
		"Movie.Title.1994.Spanish.1080p.XviD-LOL",
		"Movie Title (2020)[BDRemux AVC 1080p][E-AC3 DD Plus 5.1 Castellano-Inglés Subs]",
		"Movie Title (2020) [UHDRemux2160p HDR][DTS-HD MA 5.1 AC3 5.1 Castellano - True-HD 7.1 Atmos Inglés Subs]",
		"Movie Title (2016) [UHDRemux 2160p SDR] [Castellano DD 5.1 - Inglés DTS-HD MA 5.1 Subs]",
		"Movie Title 2022 [HDTV 720p][Cap.101][AC3 5.1 Castellano][www.pctnew.ORG]",
		"Movie Title 2022 [HDTV 720p][Cap.206][AC3 5.1 Español Castellano]",
		"Movie Title 2022 [Remux-1080p 8-bit h264 DTS-HD MA 2.0][ES.EN]-HiFi",
		"Movie Title 2022 [BDRemux 1080p AVC ES DTS-HD MA 5.1 Subs][HDO].mkv",
		"Movie.Name.2022.BluRay.1080p.H264.DTS[EN+ES].[EN+ES+IT]",
	}, assertMovieLanguages(true, 0, 3))
}

func TestParsesLanguageGerman(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_german", []string{
		"Movie.Title.1994.German.1080p.XviD-LOL",
		"Movie.Title.2016.GERMAN.DUBBED.WS.WEBRiP.XviD.REPACK-TVP",
		"Movie Title 2016 - Kampfhaehne - mkv - by Videomann",
		"Movie.Title.2016.Ger.Dub.AAC.1080p.WebDL.x264-TKP21",
		"Movie.Title.2016.Ger.AAC.1080p.WebDL.x264-TKP21",
		"Movie.Title.2016.Hun/Ger/Ita.AAC.1080p.WebDL.x264-TKP21",
		"Movie.Title.2016.1080p.10Bit.HEVC.WEBRip.HIN-ENG-GER.DD5.1.H.265",
		"Movie.Title.2016.HU-IT-DE.AAC.1080p.WebDL.x264",
		"Movie.Title.2016.SwissGerman.WEB-DL.h264-RlsGrp",
	}, assertMovieLanguages(true, 0, 4))
}

func TestParsesLanguageItalian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_italian", []string{
		"Movie.Title.1994.Italian.1080p.XviD-LOL",
		"Movie.Title.2016.ENG-FRE-ITA.AAC.1080p.WebDL.x264",
		"Movie Title 2016 (BDrip 1080p ENG-FRE-ITA) Multisub x264",
	}, assertMovieLanguages(true, 0, 5))
}

func TestParsesLanguageDanish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_danish", []string{
		"Movie.Title.1994.Danish.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 6))
}

func TestParsesLanguageDutch(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_dutch", []string{
		"Movie.Title.1994.Dutch.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 7))
}

func TestParsesLanguageJapanese(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_japanese", []string{
		"Movie.Title.1994.Japanese.1080p.XviD-LOL",
		"Movie.Title (1988) 2160p HDR 5.1 Eng - Jap x265 10bit",
		"Movie Title (1985) (1080p.AC3 ITA-ENG-JAP)",
	}, assertMovieLanguages(true, 0, 8))
}

func TestParsesLanguageIcelandic(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_icelandic", []string{
		"Movie.Title.1994.Icelandic.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 9))
}

func TestParsesLanguageChinese(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_chinese", []string{
		"Movie.Title.1994.Chinese.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 10))
}

func TestParsesLanguageRussian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_russian", []string{
		"Movie.Title.1994.Russian.1080p.XviD-LOL",
		"Movie.Title.2020.WEB-DLRip.AVC.AC3.EN.RU.ENSub.RUSub-LOL",
		"Movie Title (2020) WEB-DL (720p) Rus-Eng",
	}, assertMovieLanguages(true, 0, 11))
}

func TestParsesLanguageRomanian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_romanian", []string{
		"Movie.Title.1994.Romanian.1080p.XviD-LOL",
		"Movie.Title.1994.1080p.XviD.RoDubbed-LOL",
	}, assertMovieLanguages(true, 0, 27))
}

func TestParsesLanguageHindi(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_hindi", []string{
		"Movie.Title.1994.Hindi.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 26))
}

func TestParsesLanguageThai(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_thai", []string{
		"Movie.Title.1994.Thai.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 28))
}

func TestParsesLanguageBulgarian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_bulgarian", []string{
		"Movie.Title.1994.Bulgarian.1080p.XviD-LOL",
		"Movie.Title.1994.BGAUDIO.1080p.XviD-LOL",
		"Movie.Title.1994.BG.AUDIO.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 29))
}

func TestParsesLanguageBrazilianPortuguese(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_brazilian_portuguese", []string{
		"Movie.Title.1994.Dublado.1080p.XviD-LOL",
		"Movie.Title.2.2019.1080p.Bluray.Dublado.WWW.TPF.GRATIS",
		"Movie.Title.2014.1080p.Bluray.Brazilian.WWW.TPF.GRATIS",
		"Movie.Title.2014.1080p.AMZN.WEB-DL.DDP2.0.H.264.pt-BR.ENG-LCD",
	}, assertMovieLanguages(true, 0, 30))
}

func TestParsesLanguagePolish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_polish", []string{
		"Movie.Title.1994.Polish.1080p.XviD-LOL",
		"Movie.Title.1994.PL.1080p.XviD-LOL",
		"Movie.Title.1994.PLDUB.1080p.XviD-LOL",
		"Movie.Title.1994.DUBPL.1080p.XviD-LOL",
		"Movie.Title.1994.PL-DUB.1080p.XviD-LOL",
		"Movie.Title.1994.DUB-PL.1080p.XviD-LOL",
		"Movie.Title.1994.PLLEK.1080p.XviD-LOL",
		"Movie.Title.1994.LEKPL.1080p.XviD-LOL",
		"Movie.Title.1994.PL-LEK.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 12))
}

func TestParsesLanguagePolishSubbed(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_polish_subbed", []string{
		"Movie.Title.1994.PL-SUB.1080p.XviD-LOL",
		"Movie.Title.1994.PLSUB.1080p.XviD-LOL",
		"Movie.Title.1994.SUB-PL.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 0))
}

func TestParsesLanguageVietnamese(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_vietnamese", []string{
		"Movie.Title.1994.Vietnamese.1080p.XviD-LOL",
		"Movie.Title.1994.VIE.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 13))
}

func TestParsesLanguageSwedish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_swedish", []string{
		"Movie.Title.1994.Swedish.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 14))
}

func TestParsesLanguageNorwegian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_norwegian", []string{
		"Movie.Title.1994.Norwegian.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 15))
}

func TestParsesLanguageFinnish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_finnish", []string{
		"Movie.Title.1994.Finnish.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 16))
}

func TestParsesLanguageTurkish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_turkish", []string{
		"Movie.Title.1994.Turkish.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 17))
}

func TestParsesLanguagePortuguese(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_portuguese", []string{
		"Movie.Title.1994.Portuguese.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 18))
}

func TestParsesLanguageFlemish(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_flemish", []string{
		"Movie.Title.1994.Flemish.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 19))
}

func TestParsesLanguageGreek(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_greek", []string{
		"Movie.Title.1994.Greek.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 20))
}

func TestParsesLanguageKorean(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_korean", []string{
		"Movie.Title.1994.Korean.1080p.XviD-LOL",
		"Movie Title [2006] BDRip 720p [Kor Rus] GROUP",
		"Movie.Title.2019.KOR.1080p.HDRip.H264.AAC-GROUP",
	}, assertMovieLanguages(true, 0, 21))
}

func TestParsesLanguageHungarian(t *testing.T) {
	runFixtureInputs(t, "LanguageParserFixture.should_parse_language_hungarian", []string{
		"Movie.Title.1994.Hungarian.1080p.XviD-LOL",
	}, assertMovieLanguages(true, 0, 22))
}
