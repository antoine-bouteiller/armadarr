package series

import (
	"testing"
)

func TestParseSubtitleLanguageUnknown(t *testing.T) {
	for _, tc := range []struct {
		fileName string
	}{
		{"Series Title - S01E01 - Pilot.sub"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_subtitle_language_unknown", tc.fileName, func(f *fixtureCheck) {
			result := parseSubtitleLanguage(f.s, tc.fileName)
			wantEqual(f, "result", result, langUnknown)
		})
	}
}

func TestParseSubtitleLanguageEnglish(t *testing.T) {
	for _, tc := range []struct {
		fileName string
	}{
		{"Series Title - S01E01 - Pilot.en.sub"},
		{"Series Title - S01E01 - Pilot.EN.sub"},
		{"Series Title - S01E01 - Pilot.eng.sub"},
		{"Series Title - S01E01 - Pilot.ENG.sub"},
		{"Series Title - S01E01 - Pilot.English.sub"},
		{"Series Title - S01E01 - Pilot.english.sub"},
		{"Series Title - S01E01 - Pilot.en.cc.sub"},
		{"Series Title - S01E01 - Pilot.en.sdh.sub"},
		{"Series Title - S01E01 - Pilot.en.forced.sub"},
		{"Series Title - S01E01 - Pilot.en.sdh.forced.sub"},
		{"Series Title - S01E01 - Pilot.eng.sub"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_subtitle_language_english", tc.fileName, func(f *fixtureCheck) {
			result := parseSubtitleLanguage(f.s, tc.fileName)
			wantEqual(f, "result", result, langEnglish)
		})
	}
}

func TestParseLanguageUnknown(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Spanish Killroy was Here S02E02 Flodden 720p AMZN WEB-DL DDP5 1 H 264-NTb"},
		{"Title.the.Spanish.Series.S02E02.1080p.WEB.H264-CAKES"},
		{"Title.the.Spanish.Series.S02E06.Field.of.Cloth.of.Gold.1080p.AMZN.WEBRip.DDP5.1.x264-NTb"},
		{"Title.the.Series.2009.S01E14.Germany.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.HDTV.XviD-LOL"},
		{"Title.the.Italian.Series.S01E01.The.Family.720p.HDTV.x264-FTP"},
		{"Title.the.Italy.Series.S02E01.720p.HDTV.x264-TLA"},
		{"Series Title - S01E01 - Pilot.en.sub"},
		{"Series.Title.S01E01.SUBFRENCH.1080p.WEB.x264-GROUP"},
		{"[Judas] Series Japanese Name (Series English Name) - S02E10 [1080P][HEVC x256 10bit][Eng-Subs] (Weekly)"},
		{"Detektiv.Conan.1996.S33E39.Ger.Eng.Sub.AAC.1080p.WEB.H264-WeebPinn"},
		{"Detektiv.Conan.1996.S33E39.Ger.Eng.Fre.Sub.AAC.1080p.WEB.H264-WeebPinn"},
		{"Detektiv.Conan.1996.S33E39.Ger.Fre.Eng.Sub.AAC.1080p.WEB.H264-WeebPinn"},
		{"Detektiv.Conan.1996.S33E39.Ger.Eng.Spa.Sub.AAC.1080p.WEB.H264-WeebPinn"},
		{"Detektiv.Conan.1996.S33E39.Ger.Spa.Eng.Sub.AAC.1080p.WEB.H264-WeebPinn"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_unknown", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langUnknown)
		})
	}
}

func TestParseLanguageEnglish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.English.HDTV.XviD-LOL"},
		{"Series Title - S01E01 - Pilot.English.sub"},
		{"Series Title - S01E01 - Pilot.english.sub"},
		{"Series S02 (1999–2003)[BDRemux 1080p AVC Esp DD2.0,Ing DTS-HD5.1,Cat DD2.0 Subs][HD-Olimpo][PACK]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_english", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langEnglish)
		})
	}
}

func TestParseLanguageFrench(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.French.HDTV.XviD-LOL"},
		{"Title.the.Series.The.1x13.Tueurs.De.Flics.FR.DVDRip.XviD"},
		{"Title.S01.720p.VF.WEB-DL.AAC2.0.H.264-BTN"},
		{"Title.S01.720p.VF2.WEB-DL.AAC2.0.H.264-BTN"},
		{"Title.S01.720p.VFF.WEB-DL.AAC2.0.H.264-BTN"},
		{"Title.S01.720p.VFQ.WEB-DL.AAC2.0.H.264-BTN"},
		{"Title.S01.720p.TRUEFRENCH.WEB-DL.AAC2.0.H.264-BTN"},
		{"Series In The Middle S01 Multi VFI VO 1080p WEB x265 HEVC AAC 5.1-Papaya"},
		{"Series Title S01 AVC.1080p.Blu-ray HD.VOSTFR.VFF"},
		{"Series Title S01 Bluray 4k HDR HEVC AC3 VFF"},
		{"Series Title S01 AVC.1080p.Blu-ray Remux HD.VOSTFR.VFF"},
		{"Series Title S01 x264.720p.Blu-ray Rip HD.VOSTFR.VFF. ONLY"},
		{"Series Title S01 HEVC.2160p.Blu-ray 4K.VOSTFR.VFF. JATO"},
		{"Series_Title_S01_ENG_ITA_FRA_AAC_1080p_WebDL_x264"},
		{"Series.Title.S01.ENG-ITA-FRA.AAC.1080p.WebDL.x264"},
		{"Series Title S01 (BDrip 1080p ENG-ITA-FRA) Multisub x264"},
		{"Series.Title.S01.ENG-ITA-FRE.AAC.1080p.WebDL.x264"},
		{"Series Title S01 (BDrip 1080p ENG-ITA-FRE) Multisub x264"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_french", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langFrench)
		})
	}
}

func TestParseLanguageFrenchEnglish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series Title S01 1080p Eng Fra [mkvonly]"},
		{"Series Title S01 Eng Fre Multi Subs 720p [H264 mp4]"},
		{"Series-Title-S01-[DVDRip]-H264-Fra-Ac3-2-0-Eng-5-1"},
		{"Series Title S01 1080p FR ENG [mkvonly]"},
		{"Series Title S01 1080p ENG FR [mkvonly]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_french_english", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langFrench)
			wantContains(f, "result", result, langEnglish)
		})
	}
}

func TestParseLanguageSpanish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Spanish.HDTV.XviD-LOL"},
		{"Series Title - Temporada 1 [HDTV 720p][Cap.101][AC3 5.1 Castellano][www.pctnew.ORG]"},
		{"Series Title - Temporada 2 [HDTV 720p][Cap.206][AC3 5.1 Español Castellano]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_spanish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langSpanish)
		})
	}
}

func TestParseLanguageGerman(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.German.HDTV.XviD-LOL"},
		{"Title.the.Series.S04E15.Brotherly.Love.GERMAN.DUBBED.WS.WEBRiP.XviD.REPACK-TVP"},
		{"The Series Title - S02E16 - Kampfhaehne - mkv - by Videomann"},
		{"Series.Title.S01E03.Ger.Dub.AAC.1080p.WebDL.x264-TKP21"},
		{"Series Title S01 Eng Fre Ger Ita Spa Cze Jpn 2160p BluRay Remux DV HDR HEVC Atmos SGF"},
		{"Series Title.S01.Eng.Fre.Ger.Ita.Por.Spa.2160p.WEBMux.DV.HDR.HEVC.Atmos-SGF"},
		{"Series.Title.S02E10.Episode.Title.German.DL.BD.x264-TVS"},
		{"Series Title S01 Eng Fre Ger Ita Por Spa 2160p WEBMux HDR HEVC DDP SGF"},
		{"Series Title S01 KOREAN ENG FRA GER ITA SPA MULTI 2160p NF WEB DL DDP5 1 DV HDR x265 Atmos MassModz"},
		{"Series.Title.S02E09.EpisodeName.German.DL.BD.x264-TVS"},
		{"Series.Title.S01E10.EpisodeName.SwissGerman.WEB-DL.h264-RlsGrp"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_german", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langGerman)
		})
	}
}

func TestParseLanguageItalian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Italian.HDTV.XviD-LOL"},
		{"Title.the.Series.1x19.ita.720p.bdmux.x264-novarip"},
		{"Title.the.Series.ENG-FRE-ITA.AAC.1080p.WebDL.x264"},
		{"Title the Series (BDrip 1080p ENG-FRE-ITA) Multisub x264"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_italian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langItalian)
		})
	}
}

func TestParseLanguageDanish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Danish.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_danish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langDanish)
		})
	}
}

func TestParseLanguageDutch(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Dutch.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_dutch", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langDutch)
		})
	}
}

func TestParseLanguageJapanese(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Japanese.HDTV.XviD-LOL"},
		{"[Erai-raws] To Be Series - 14 (JA) [1080p CR WEB-DL AVC AAC][MultiSub]"},
		{"Spicchi di Series [Stagione 1] [COMPLETA] [1080p H265 ITA AAC JAP AC3 SUB ITA ENG] [by oldbelle]"},
		{"Detective Series - Stagione 1 e01-29 (1996) [COMPLETA] 1080p H265 Ita Ac3 Jap Aac Sub Ita Eng [BDmux by thegatto][T7ST]"},
		{"7th Series (2024) [Stagione 1] [COMPLETA] [1080p H265 JAP AAC 2.0 SUB ITA-ENG] [By Seregorn]\nand"},
		{"Solo Series (2025) Stagione 1 [01/24] [IN CORSO] [1080p H265 JPN AAC SUB ITA ENG] [WebRip]"},
		{"Le Series - Stagione 5 [COMPLETA] 1080p H264 ITA JPN EAC3 AAC SUB ITA JPN - UBI CreW"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_japanese", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langJapanese)
		})
	}
}

func TestParseLanguageIcelandic(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Icelandic.HDTV.XviD-LOL"},
		{"Title.the.Series.S01E03.1080p.WEB-DL.DD5.1.H.264-SbR Icelandic"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_icelandic", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langIcelandic)
		})
	}
}

func TestParseLanguageChinese(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Chinese.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.Cantonese.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.Mandarin.HDTV.XviD-LOL"},
		{"[abc] My Series - 01 [CHS]"},
		{"[abc] My Series - 01 [CHT]"},
		{"[abc] My Series - 01 [BIG5]"},
		{"[abc] My Series - 01 [GB]"},
		{"[abc] My Series - 01 [繁中]"},
		{"[abc] My Series - 01 [繁体]"},
		{"[abc] My Series - 01 [简繁外挂]"},
		{"[abc] My Series - 01 [简繁内封字幕]"},
		{"[ABC字幕组] My Series - 01 [HDTV]"},
		{"[喵萌奶茶屋&LoliHouse] 拳愿阿修罗 / Kengan Ashura - 17 [WebRip 1080p HEVC-10bit AAC][中日双语字幕]"},
		{"Series.Towards.You.S01.国语音轨.2023.1080p.NF.WEB-DL.H264.DDP2.0-SeeWEB"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_chinese", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langChinese)
		})
	}
}

func TestParseLanguageKorean(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Korean.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_korean", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langKorean)
		})
	}
}

func TestParseLanguageLatvian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E08.2160p.WEB-DL.LAV.ENG"},
		{"Title.the.Series.S01.COMPLETE.2009.1080p.WEB-DL.x264.AVC.AAC.LT.LV.RU"},
		{"Title.the.Series.S03.1080p.WEB.x264.LAT.ENG"},
		{"Title.the.Series.S02E02.LATViAN.1080p.WEB.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_latvian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langLatvian)
		})
	}
}

func TestParseLanguageRussian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Russian.HDTV.XviD-LOL"},
		{"Title.the.Series.S01E01.1080p.WEB-DL.Rus.Eng.TVKlondike"},
		{"Title.the.Series.S01.COMPLETE.2009.1080p.WEB-DL.x264.AVC.AAC.LT.LV.RU"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_russian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langRussian)
		})
	}
}

func TestParseLanguagePolish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Polish.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.PL.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.PLLEK.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.PL-LEK.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.LEKPL.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.LEK-PL.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.PLDUB.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.PL-DUB.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.DUBPL.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.DUB-PL.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_polish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langPolish)
		})
	}
}

func TestParseLanguageVietnamese(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Vietnamese.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_vietnamese", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langVietnamese)
		})
	}
}

func TestParseLanguageSwedish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Swedish.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_swedish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langSwedish)
		})
	}
}

func TestParseLanguageNorwegian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Norwegian.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_norwegian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langNorwegian)
		})
	}
}

func TestParseLanguageFinnish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Finnish.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_finnish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langFinnish)
		})
	}
}

func TestParseLanguageTurkish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Turkish.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_turkish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langTurkish)
		})
	}
}

func TestParseLanguagePortuguese(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Portuguese.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_portuguese", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langPortuguese)
		})
	}
}

func TestParseLanguageFlemish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.S01E01.FLEMISH.HDTV.x264-BRiGAND"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_flemish", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langFlemish)
		})
	}
}

func TestParseLanguageGreek(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.S03E13.Greek.PDTV.XviD-Ouzo"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_greek", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langGreek)
		})
	}
}

func TestParseLanguageHungarian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.HDTV.XviD.HUNDUB-LOL"},
		{"Title.the.Series.2009.S01E14.HDTV.XviD.ENG.HUN-LOL"},
		{"Title.the.Series.2009.S01E14.HDTV.XviD.HUN-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_hungarian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langHungarian)
		})
	}
}

func TestParseLanguageHebrew(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.S01-03.DVDRip.HebDub"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_hebrew", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langHebrew)
		})
	}
}

func TestParseLanguageLithuanian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.S05E01.WEBRip.x264.AC3.LT.EN-CNN"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_lithuanian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langLithuanian)
		})
	}
}

func TestParseLanguageCzech(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.\u200bS07E11.\u200bWEB Rip.\u200bXviD.\u200bLouige-\u200bCZ.\u200bEN.\u200b5.\u200b1"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_czech", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langCzech)
		})
	}
}

func TestParseLanguageArabic(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series Title.S01.ARABIC.COMPLETE.720p.NF.WEBRip.x264-PTV"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_arabic", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langArabic)
		})
	}
}

func TestParseLanguageHindi(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"The Shadow Series S01 E01-08 WebRip Dual Audio [Hindi 5.1] 720p x264 AAC ESub"},
		{"The Final Sonarr (2020) S04 Complete 720p NF WEBRip [Hindi] Dual audio"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_hindi", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langHindi)
		})
	}
}

func TestParseLanguageBulgarian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Bulgarian.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.BGAUDIO.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.BG.AUDIO.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_bulgarian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langBulgarian)
		})
	}
}

func TestParseLanguageMalayalam(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series Title S01E01 Malayalam.1080p.WebRip.AVC.5.1-Rjaa"},
		{"Series Title S01E01 Malayalam DVDRip XviD 5.1 ESub MTR"},
		{"Series.Title.S01E01.DVDRip.1CD.Malayalam.Xvid.MP3 @Mastitorrents"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_malayalam", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langMalayalam)
		})
	}
}

func TestParseLanguageUkrainian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Гало(Сезон 1, серії 1-5) / SeriesTitle(Season 1, episodes 1-5) (2022) WEBRip-AVC Ukr/Eng"},
		{"Архів 81 (Сезон 1) / Series 81 (Season 1) (2022) WEB-DLRip-AVC Ukr/Eng | Sub Ukr/Eng"},
		{"Книга Боби Фетта(Сезон 1) / Series Title(Season 1) (2021) WEB-DLRip Ukr/Eng"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_ukrainian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langUkrainian)
		})
	}
}

func TestParseLanguageSlovak(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2022.S02E22.Slovak.HDTV.XviD-LOL"},
		{"Title.the.Series.2021.S01E11.HDTV.XviD.ENG.SK-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_slovak", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langSlovak)
		})
	}
}

func TestParseLanguageThai(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Thai.Series.Title.S01.THAI.1080p.WEBRip.x265-RARBG"},
		{"Series.Title.S02.THAI.1080p.NF.WEBRip.DDP2.0.x264-PAAI[rartv]"},
		{"Series.Title.S01.THAI.1080p.NF.WEBRip.DDP5.1.x264-NTG[rartv]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_thai", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langThai)
		})
	}
}

func TestParseLanguagePortugueseBrazil(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Title.the.Series.2009.S01E14.Brazilian.HDTV.XviD-LOL"},
		{"Title.the.Series.2009.S01E14.Dublado.HDTV.XviD-LOL"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_portuguese_brazil", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langPortugueseBrazil)
		})
	}
}

func TestParseLanguageSpanishLatino(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series.Title.S01.2019.720p_Eng-Spa(Latino)_MovieClubMx"},
		{"Series.Title.1.WEB-DL.720p.Complete.Latino.YG"},
		{"Series.Title.S08E01.1080p.WEB.H264.Latino.YG"},
		{"Series Title latino"},
		{"Series Title (Temporada 11 Completa) Audio Dual Ingles/Latino 1920x1080"},
		{"series title 7x4 audio latino"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_spanish_latino", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langSpanishLatino)
		})
	}
}

func TestParseLanguageRomanian(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"TV.Series.S01.720p.WEB-DL.RoDubbed-RLSGRP"},
		{"TV Series S22E36 ROMANIAN 1080p WEB-DL AAC 2.0 H.264-RLSGRP"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_romanian", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langRomanian)
		})
	}
}

func TestParseLanguageCatalan(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series S02 (2009–2013)[BDRemux 1080p AVC Cat.DD2.0,Subs][HD-Olimpo][PACK]"},
		{"Series S02 (2009–2013)[BDRemux 1080p AVC Esp.DD2.0,Ing.DD2.0,Cat.DD2.0,Subs][HD-Olimpo][PACK]"},
		{"Series S02 (1999–2003)[BDRemux 1080p AVC Esp DD2.0,Ing DTS-HD5.1,Cat DD2.0 Subs][HD-Olimpo][PACK]"},
		{"Series S01 [WEB-DL NF 1080p EAC3 2.0 esp cat Subs][HDOlimpo]"},
		{"Series S02E08 M+ WEBDL 1080p SPA-CAT DD5.1 SUBS x264"},
		{"Series Title S02 (2021) [WEB-DL 1080p Castellano DD 5.1 - Catalán DD 5.1 Subs] [HDOlimpo]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_language_catalan", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantContains(f, "result", result, langCatalan)
		})
	}
}

func TestParseHindiAndEnglish(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"The Shadow Series S01 E01-08 WebRip Dual Audio [Hindi 5.1 + English 5.1] 720p x264 AAC ESub"},
		{"The Final Sonarr (2020) S04 Complete 720p NF WEBRip [Hindi+English] Dual audio"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_hindi_and_english", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantEquivalent(f, "result", result, []int{langHindi, langEnglish})
		})
	}
}

func TestParseSpanishAndCatalan(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series S01 [WEB-DL NF 1080p EAC3 2.0 esp cat Subs][HDOlimpo]"},
		{"Series S02E08 M+ WEBDL 1080p SPA-CAT DD5.1 SUBS x264"},
		{"Series Title S02 (2021) [WEB-DL 1080p Castellano DD 5.1 - Catalán DD 5.1 Subs] [HDOlimpo]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_spanish_and_catalan", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantEquivalent(f, "result", result, []int{langSpanish, langCatalan})
		})
	}
}

func TestParseEnglishSpanishAndCatalan(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
	}{
		{"Series S02 (2009–2013)[BDRemux 1080p AVC Esp.DD2.0,Ing.DD2.0,Cat.DD2.0,Subs][HD-Olimpo][PACK]"},
		{"Series S02 (1999–2003)[BDRemux 1080p AVC Esp DD2.0,Ing DTS-HD5.1,Cat DD2.0 Subs][HD-Olimpo][PACK]"},
	} {
		runFixture(t, "LanguageParserFixture.should_parse_english_spanish_and_catalan", tc.postTitle, func(f *fixtureCheck) {
			result := parseLanguages(f.s, tc.postTitle)
			wantEquivalent(f, "result", result, []int{langEnglish, langSpanish, langCatalan})
		})
	}
}
