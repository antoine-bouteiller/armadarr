package movie

import (
	"testing"
)

func TestParsesTs(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_ts", []fixtureValue[qualityExpectation]{
		{"Movie.Title.3.2017.720p.TSRip.x264.AAC-Ozlem", qualityExpectation{2, 720, 0, false}},
		{"Movie: Title (2024) TeleSynch 720p | HEVC-FILVOVAN", qualityExpectation{2, 720, 0, false}},
	}, assertQuality)
}

func TestParsesCam(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_cam", []fixtureValue[qualityExpectation]{
		{"Movie Name 2018 NEW PROPER 720p HD-CAM X264 HQ-CPG", qualityExpectation{1, 0, 0, true}},
		{"Movie Name (2022) 1080p HQCAM ENG x264 AAC - QRips", qualityExpectation{1, 0, 0, false}},
		{"Movie Name (2018) 720p Hindi HQ CAMrip x264 AAC 1.4GB", qualityExpectation{1, 0, 0, false}},
		{"Movie Name (2022) New HDCAMRip 1080p [Love Rulz]", qualityExpectation{1, 0, 0, false}},
		{"Movie.Name.2024.NEWCAM.1080p.HEVC.AC3.English-RypS", qualityExpectation{1, 0, 0, false}},
	}, assertQuality)
}

func TestParsesSdtvQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_sdtv_quality", []fixtureValue[qualityExpectation]{
		{"S07E23 .avi ", qualityExpectation{6, 480, 0, false}},
		{"Movie Name S02E01 HDTV XviD 2HD", qualityExpectation{6, 480, 0, false}},
		{"Movie Name S05E11 PROPER HDTV XviD 2HD", qualityExpectation{6, 480, 0, true}},
		{"Movie Name S02E08 HDTV x264 FTP", qualityExpectation{6, 480, 0, false}},
		{"Movie.Name.2011.S02E01.WS.PDTV.x264-TLA", qualityExpectation{6, 480, 0, false}},
		{"Movie Name.2011.S02E01.WS.PDTV.x264-REPACK-TLA", qualityExpectation{6, 480, 0, true}},
		{"Movie Name S01E04 DSR x264 2HD", qualityExpectation{6, 480, 0, false}},
		{"Movie Name S01E04 Mexicos Death Train DSR x264 MiNDTHEGAP", qualityExpectation{6, 480, 0, false}},
		{"Movie Name S11E03 has no periods or extension HDTV", qualityExpectation{6, 480, 0, false}},
		{"Movie Name.S04E05.HDTV.XviD-LOL", qualityExpectation{6, 480, 0, false}},
		{"Some.Movie.S02E15.avi", qualityExpectation{6, 480, 0, false}},
		{"Some.Movie.S02E15.xvid", qualityExpectation{6, 480, 0, false}},
		{"Some.Movie.S02E15.divx", qualityExpectation{6, 480, 0, false}},
		{"Some.Movie.S03E06.HDTV-WiDE", qualityExpectation{6, 480, 0, false}},
		{"Movie Name.S10E27.WS.DSR.XviD-2HD", qualityExpectation{6, 480, 0, false}},
		{"Movie Name.S03.TVRip.XviD-NOGRP", qualityExpectation{6, 480, 0, false}},
	}, assertQuality)
}

func TestParsesDvdQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_dvd_quality", []fixtureValue[qualityExpectation]{
		{"Some.Movie.S03E06.DVDRip.XviD-WiDE", qualityExpectation{5, 0, 0, false}},
		{"Some.Movie.S03E06.DVD.Rip.XviD-WiDE", qualityExpectation{5, 0, 0, false}},
		{"the.Movie Name.1x13.circles.ws.xvidvd-tns", qualityExpectation{5, 0, 0, false}},
		{"the_movie.9x18.sunshine_days.ac3.ws_dvdrip_xvid-fov.avi", qualityExpectation{5, 0, 0, false}},
		{"The.Third.Movie Name.2008.DVDRip.360p.H264 iPod -20-40", qualityExpectation{5, 0, 0, false}},
		{"SomeMovie.2018.DVDRip.ts", qualityExpectation{5, 0, 0, false}},
	}, assertQuality)
}

func TestParsesDvdrQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_dvdr_quality", []fixtureValue[qualityExpectation]{
		{"Some.Movie.Magic.Rainbow.2007.DVD5.NTSC", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.Magic.Rainbow.2007.DVD9.NTSC", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.Magic.Rainbow.2007.DVDR.NTSC", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.Magic.Rainbow.2007.DVD-R.NTSC", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.2020.PAL.2xDVD9", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.2000.2DVD5", qualityExpectation{5, 480, 5, false}},
		{"Some.Movie.2005.PAL.MDVDR-SOMegRoUP", qualityExpectation{5, 480, 5, false}},
	}, assertQuality)
}

func TestParsesWebdl480pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webdl480p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.S01E10.The.Leviathan.480p.WEB-DL.x264-mSD", qualityExpectation{7, 480, 0, false}},
		{"Movie.Name.S04E10.Glee.Actually.480p.WEB-DL.x264-mSD", qualityExpectation{7, 480, 0, false}},
		{"Movie.Name.S06E11.The.Santa.Simulation.480p.WEB-DL.x264-mSD", qualityExpectation{7, 480, 0, false}},
		{"Movie.Name.S02E04.480p.WEB.DL.nSD.x264-NhaNc3", qualityExpectation{7, 480, 0, false}},
		{"[HorribleSubs] Movie Title! 2018 [Web][MKV][h264][480p][AAC 2.0][Softsubs (HorribleSubs)]", qualityExpectation{7, 480, 0, false}},
		{"[SubsPlease] Movie Title (540p) [AB649D32].mkv", qualityExpectation{7, 480, 0, false}},
		{"[Erai-raws] Movie Title [540p][Multiple Subtitle].mkv", qualityExpectation{7, 480, 0, false}},
	}, assertQuality)
}

func TestParsesWebrip480pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webrip480p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.1x04.ITA.WEBMux.x264-NovaRip", qualityExpectation{8, 480, 0, false}},
	}, assertQuality)
}

func TestParsesBluray480pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_bluray480p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name (BD)(640x480(RAW) (BATCH 1) (1-13)", qualityExpectation{9, 480, 0, false}},
		{"Movie.Name.S01E05.480p.BluRay.DD5.1.x264-HiSD", qualityExpectation{9, 480, 0, false}},
		{"Movie.Name.S03E01-06.DUAL.BDRip.AC3.-HELLYWOOD", qualityExpectation{9, 480, 0, false}},
		{"Movie.Name.2011.LIMITED.BluRay.360p.H264-20-40", qualityExpectation{9, 480, 0, false}},
		{"Movie.Name.2011.BluRay.480i.DD.2.0.AVC.REMUX-FraMeSToR", qualityExpectation{9, 480, 0, false}},
		{"Movie.Name.2011.480i.DD.2.0.AVC.REMUX-FraMeSToR", qualityExpectation{9, 480, 0, false}},
	}, assertQuality)
}

func TestParsesHdtv720pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_hdtv720p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Name - S01E01 - Title [HDTV]", qualityExpectation{6, 720, 0, false}},
		{"Movie Name - S01E01 - Title [HDTV-720p]", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name S04E87 REPACK 720p HDTV x264 aAF", qualityExpectation{6, 720, 0, true}},
		{"S07E23 - [HDTV-720p].mkv ", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name - S22E03 - MoneyBART - HD TV.mkv", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name.S08E05.720p.HDTV.X264-DIMENSION", qualityExpectation{6, 720, 0, false}},
		{"E:\\Downloads\\tv\\Movie.Name.S01E01.720p.HDTV\\ajifajjjeaeaeqwer_eppj.avi", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name.S01E08.Tourmaline.Nepal.720p.HDTV.x264-DHD", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name.US.S12E17.HR.WS.PDTV.X264-DIMENSION", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name.The.Lost.Pilots.Movie.HR.WS.PDTV.x264-DHD", qualityExpectation{6, 720, 0, false}},
		{"Movie.Name.The.Lost.Pilots.Movie.HR.WS.PDTV.x264-DHD-Remux.mkv", qualityExpectation{6, 720, 0, false}},
	}, assertQuality)
}

func TestParsesHdtv1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_hdtv1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Name.S07E01.ARE.YOU.1080P.HDTV.X264-QCF", qualityExpectation{6, 1080, 0, false}},
		{"Movie Name.S07E01.ARE.YOU.1080P.HDTV.x264-QCF", qualityExpectation{6, 1080, 0, false}},
		{"Movie Name.S07E01.ARE.YOU.1080P.HDTV.proper.X264-QCF", qualityExpectation{6, 1080, 0, true}},
		{"Movie Name - S01E01 - Title [HDTV-1080p]", qualityExpectation{6, 1080, 0, false}},
		{"Movie.Name.2020.1080i.HDTV.DD5.1.H.264-NOGRP", qualityExpectation{6, 1080, 0, false}},
	}, assertQuality)
}

func TestParsesHdtv2160pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_hdtv2160p_quality", []fixtureValue[qualityExpectation]{
		{"[NOGRP][国漫][诛仙][Movie Title 2022][19][HEVC][GB][4K]", qualityExpectation{6, 2160, 0, false}},
	}, assertQuality)
}

func TestParsesWebdl720pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webdl720p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Name S01E04 Mexicos Death Train 720p WEB DL", qualityExpectation{7, 720, 0, false}},
		{"Movie Name S02E21 720p WEB DL DD5 1 H 264", qualityExpectation{7, 720, 0, false}},
		{"Movie Name S04E22 720p WEB DL DD5 1 H 264 NFHD", qualityExpectation{7, 720, 0, false}},
		{"Movie Name - S11E06 - D-Yikes! - 720p WEB-DL.mkv", qualityExpectation{7, 720, 0, false}},
		{"Some.Movie.S02E15.720p.WEB-DL.DD5.1.H.264-SURFER", qualityExpectation{7, 720, 0, false}},
		{"S07E23 - [WEBDL].mkv ", qualityExpectation{7, 720, 0, false}},
		{"Movie Name S04E22 720p WEB-DL DD5.1 H264-EbP.mkv", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.S04.720p.Web-Dl.Dd5.1.h264-P2PACK", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.S02E04.720p.WEB.DL.nSD.x264-NhaNc3", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.S04E25.720p.iTunesHD.AVC-TVS", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.S06E23.720p.WebHD.h264-euHD", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.2016.03.14.720p.WEB.x264-spamTV", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.2016.03.14.720p.WEB.h264-spamTV", qualityExpectation{7, 720, 0, false}},
		{"Movie Name.S01E01.The.Insanity.Principle.720p.WEB-DL.DD5.1.H.264-BD", qualityExpectation{7, 720, 0, false}},
		{"[HorribleSubs] Movie Title! 2018 [Web][MKV][h264][720p][AAC 2.0][Softsubs (HorribleSubs)]", qualityExpectation{7, 720, 0, false}},
		{"[HorribleSubs] Movie Title! 2018 [Web][MKV][h264][AAC 2.0][Softsubs (HorribleSubs)]", qualityExpectation{7, 720, 0, false}},
		{"Movie.Title.2013.960p.WEB-DL.AAC2.0.H.264-squalor", qualityExpectation{7, 720, 0, false}},
		{"Movie.Title.2021.DP.WEB.720p.DDP.5.1.H.264.PLEX", qualityExpectation{7, 720, 0, false}},
	}, assertQuality)
}

func TestParsesWebrip720pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webrip720p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Title.ITA.720p.WEBMux.x264-NovaRip", qualityExpectation{8, 720, 0, false}},
		{"Movie Name.S04E01.720p.WEBRip.AAC2.0.x264-NFRiP", qualityExpectation{8, 720, 0, false}},
	}, assertQuality)
}

func TestParsesWebdl1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webdl1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Name S09E03 1080p WEB DL DD5 1 H264 NFHD", qualityExpectation{7, 1080, 0, false}},
		{"Movie Name S10E03 1080p WEB DL DD5 1 H 264 NFHD", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.S08E01.1080p.WEB-DL.DD5.1.H264-NFHD", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.S08E01.1080p.WEB-DL.proper.AAC2.0.H.264", qualityExpectation{7, 1080, 0, true}},
		{"Movie Name S10E03 1080p WEB DL DD5 1 H 264 REPACK NFHD", qualityExpectation{7, 1080, 0, true}},
		{"Movie.Name.S04E09.Swan.Song.1080p.WEB-DL.DD5.1.H.264-ECI", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.S06E11.The.Santa.Simulation.1080p.WEB-DL.DD5.1.H.264", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.Baby.S01E02.Night.2.[WEBDL-1080p].mkv", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.2016.03.14.1080p.WEB.x264-spamTV", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.2016.03.14.1080p.WEB.h264-spamTV", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.S01.1080p.WEB-DL.AAC2.0.AVC-TrollHD", qualityExpectation{7, 1080, 0, false}},
		{"Series Title S06E08 1080p WEB h264-EXCLUSIVE", qualityExpectation{7, 1080, 0, false}},
		{"Series Title S06E08 No One PROPER 1080p WEB DD5 1 H 264-EXCLUSIVE", qualityExpectation{7, 1080, 0, true}},
		{"Series Title S06E08 No One PROPER 1080p WEB H 264-EXCLUSIVE", qualityExpectation{7, 1080, 0, true}},
		{"The.Movie.Name.S25E21.Pay.Pal.1080p.WEB-DL.DD5.1.H.264-NTb", qualityExpectation{7, 1080, 0, false}},
		{"The.Movie.Name.2017.1080p.WEB-DL.DD5.1.H.264.Remux.-NTb", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.2019.1080p.AMZN.WEB-DL.DDP5.1.H.264-NTG", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.2020.1080p.AMZN.WEB...", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Name.2020.1080p.AMZN.WEB.", qualityExpectation{7, 1080, 0, false}},
		{"Movie Title - 2020 1080p Viva MKV WEB", qualityExpectation{7, 1080, 0, false}},
		{"[HorribleSubs] Movie Title! 2018 [Web][MKV][h264][1080p][AAC 2.0][Softsubs (HorribleSubs)]", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Title.2020.MULTi.1080p.WEB.H264-ALLDAYiN (S:285/L:11)", qualityExpectation{7, 1080, 0, false}},
		{"Movie Title (2020) MULTi WEB 1080p x264-JiHEFF (S:317/L:28)", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Titles.2020.1080p.NF.WEB.DD2.0.x264-SNEAkY", qualityExpectation{7, 1080, 0, false}},
		{"The.Movie.2022.NORDiC.1080p.DV.HDR.WEB.H 265-NiDHUG", qualityExpectation{7, 1080, 0, false}},
		{"Movie Title 2018 [WEB 1080p HEVC Opus] [Netaro]", qualityExpectation{7, 1080, 0, false}},
		{"Movie Title 2018 (WEB 1080p HEVC Opus) [Netaro]", qualityExpectation{7, 1080, 0, false}},
		{"Movie.Title.2024.German.Dubbed.DL.AAC.1080p.WEB.AVC-GROUP", qualityExpectation{7, 1080, 0, false}},
	}, assertQuality)
}

func TestParsesWebrip1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webrip1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.S04E01.iNTERNAL.1080p.WEBRip.x264-QRUS", qualityExpectation{8, 1080, 0, false}},
		{"Movie.Name.1x04.ITA.1080p.WEBMux.x264-NovaRip", qualityExpectation{8, 1080, 0, false}},
		{"Movie.Name.2019.S02E07.Chapter.15.The.Believer.4Kto1080p.DSNYP.Webrip.x265.10bit.EAC3.5.1.Atmos.GokiTAoE", qualityExpectation{8, 1080, 0, false}},
		{"Movie.Title.2019.1080p.AMZN.WEB-Rip.DDP.5.1.HEVC", qualityExpectation{8, 1080, 0, false}},
	}, assertQuality)
}

func TestParsesWebdl2160pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webdl2160p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.2016.03.14.2160p.WEB.x264-spamTV", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2016.03.14.2160p.WEB.h264-spamTV", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2016.03.14.2160p.WEB.PROPER.h264-spamTV", qualityExpectation{7, 2160, 0, true}},
		{"[HorribleSubs] Movie Title! 2018 [Web][MKV][h264][2160p][AAC 2.0][Softsubs (HorribleSubs)]", qualityExpectation{7, 2160, 0, false}},
		{"Movie Name 2020 WEB-DL 4K H265 10bit HDR DDP5.1 Atmos-PTerWEB", qualityExpectation{7, 2160, 0, false}},
		{"The.Movie.2022.NORDiC.2160p.DV.HDR.WEB.H.265-NiDHUG", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2024.German.Dubbed.DL.AAC.2160p.DV.HDR.WEB.HEVC-GROUP", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2024.German.AC3D.DL.2160p.Hybrid.WEB.DV.HDR10Plus.HEVC-GROUP", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2024.German.Atmos.Dubbed.DL.2160p.Hybrid.WEB.DV.HDR10Plus.HEVC-GROUP", qualityExpectation{7, 2160, 0, false}},
		{"Movie.Name.2024.German.EAC3D.DL.2160p.Hybrid.WEB.DV.HDR10Plus.HEVC-GROUP", qualityExpectation{7, 2160, 0, false}},
	}, assertQuality)
}

func TestParsesWebrip2160pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_webrip2160p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Name S01E01.2160P AMZN WEBRIP DD2.0 HI10P X264-TROLLUHD", qualityExpectation{8, 2160, 0, false}},
		{"Movie ADD Name S01E01.2160P AMZN WEBRIP DD2.0 X264-TROLLUHD", qualityExpectation{8, 2160, 0, false}},
		{"Movie.Name.S01E01.2160p.AMZN.WEBRip.DD2.0.Hi10p.X264-TrollUHD", qualityExpectation{8, 2160, 0, false}},
		{"Movie Name S01E01 2160p AMZN WEBRip DD2.0 Hi10P x264-TrollUHD", qualityExpectation{8, 2160, 0, false}},
	}, assertQuality)
}

func TestParsesBluray720pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_bluray720p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.S03E01-06.DUAL.Bluray.AC3.-HELLYWOOD.avi", qualityExpectation{9, 720, 0, false}},
		{"Movie Name - S01E03 - Come Fly With Me - 720p BluRay.mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie Name.S03E01.The Electric Can Opener Fluctuation.m2ts", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.S01E02.Chained.Heat.[Bluray720p].mkv", qualityExpectation{9, 720, 0, false}},
		{"[FFF] Movie Name - 01 [BD][720p-AAC][0601BED4]", qualityExpectation{9, 720, 0, false}},
		{"[coldhell] Movie v3 [BD720p][03192D4C]", qualityExpectation{9, 720, 0, false}},
		{"[RandomRemux] Movie - 01 [720p BD][043EA407].mkv", qualityExpectation{9, 720, 0, false}},
		{"[Kaylith] Movie Friends Movies - 01 [BD 720p AAC][B7EEE164].mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.S03E01-06.DUAL.Blu-ray.AC3.-HELLYWOOD.avi", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.S03E01-06.DUAL.720p.Blu-ray.AC3.-HELLYWOOD.avi", qualityExpectation{9, 720, 0, false}},
		{"[Elysium]Movie.Name.01(BD.720p.AAC.DA)[0BB96AD8].mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.S01E01.33.720p.HDDVD.x264-SiNNERS.mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.S01E07.RERIP.720p.BluRay.x264-DEMAND", qualityExpectation{9, 720, 0, true}},
		{"Movie.Name.2016.2018.720p.MBluRay.x264-CRUELTY.mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.2019.720p.MBLURAY.x264-MBLURAYFANS.mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name2017.720p.MBluRay.x264-TREBLE.mkv", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.2.Parte.2.ITA-ENG.720p.BDMux.DD5.1.x264-DarkSideMux", qualityExpectation{9, 720, 0, false}},
		{"Movie.Hunter.2018.720p.Blu-ray.Remux.AVC.FLAC.2.0-SiCFoI", qualityExpectation{9, 720, 0, false}},
		{"Movie.Name.2011.720p.DD.2.0.AVC.REMUX-FraMeSToR", qualityExpectation{9, 720, 0, false}},
	}, assertQuality)
}

func TestParsesBluray1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_bluray1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie Title - S01E03 - Come Fly With Me - 1080p BluRay.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.S02E13.1080p.BluRay.x264-AVCDVD", qualityExpectation{9, 1080, 0, false}},
		{"Movie.S01E02.Chained.Heat.[Bluray1080p].mkv", qualityExpectation{9, 1080, 0, false}},
		{"[FFF] Movie no Muromi-san - 10 [BD][1080p-FLAC][0C4091AF]", qualityExpectation{9, 1080, 0, false}},
		{"[coldhell] Movie v2 [BD1080p][5A45EABE].mkv", qualityExpectation{9, 1080, 0, false}},
		{"[Kaylith] Movie Friends Specials - 01 [BD 1080p FLAC][429FD8C7].mkv", qualityExpectation{9, 1080, 0, false}},
		{"[Zurako] Log Movie - 01 - The Movie (BD 1080p AAC) [7AE12174].mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.S03E01-06.DUAL.1080p.Blu-ray.AC3.-HELLYWOOD.avi", qualityExpectation{9, 1080, 0, false}},
		{"[Coalgirls]_Movie!!_01_(1920x1080_Blu-ray_FLAC)_[8370CB8F].mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2016.2018.1080p.MBluRay.x264-CRUELTY.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2019.1080p.MBLURAY.x264-MBLURAYFANS.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name2017.1080p.MBluRay.x264-TREBLE.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2011.UHD.BluRay.DD5.1.HDR.x265-CtrlHD/ctrlhd-rotpota-1080p.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie Name 2005 1080p UHD BluRay DD+7.1 x264-LoRD.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2011.1080p.UHD.BluRay.DD5.1.HDR.x265-CtrlHD.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2016.German.DTS.DL.1080p.UHDBD.x265-TDO.mkv", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Name.2021.1080p.BDLight.x265-AVCDVD", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.2012.German.DL.1080p.UHD2BD.x264-QfG", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.2005.1080p.HDDVDRip.x264", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.2019.German.DL.1080p.HDR.UHDBDRip.AV1-GROUP", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.2014.German.OPUS.DL.1080p.UHDBDRiP.HDR.AV1-GROUP", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.1999.German.DL.1080p.HDR.UHDBDRip.AV1-GROUP", qualityExpectation{9, 1080, 0, false}},
		{"Movie.Title.1993.Uncut.German.DL.1080p.HDR.UHDBDRip.h265-GROUP", qualityExpectation{9, 1080, 0, false}},
	}, assertQuality)
}

func TestParsesBluray2160pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_bluray2160p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.S01E02.Chained.Heat.[Bluray2160p].mkv", qualityExpectation{9, 2160, 0, false}},
		{"[FFF] Movie no Movie-san - 10 [BD][2160p-FLAC][0C4091AF]", qualityExpectation{9, 2160, 0, false}},
		{"[coldhell] Movie v2 [BD2160p][5A45EABE].mkv", qualityExpectation{9, 2160, 0, false}},
		{"[Kaylith] Movie Friends Specials - 01 [BD 2160p FLAC][429FD8C7].mkv", qualityExpectation{9, 2160, 0, false}},
		{"[Zurako] Log Movie - 01 - The Movie (BD 2160p AAC) [7AE12174].mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.S03E01-06.DUAL.2160p.Blu-ray.AC3.-HELLYWOOD.avi", qualityExpectation{9, 2160, 0, false}},
		{"[Coalgirls]_Movie!!_01_(3840x2160_Blu-ray_FLAC)_[8370CB8F].mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2016.2018.2160p.MBluRay.x264-CRUELTY.mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2019.2160p.MBLURAY.x264-MBLURAYFANS.mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2017.2160p.MBluRay.x264-TREBLE.mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Name.2020.German.UHDBD.2160p.HDR10.HEVC.EAC3.DL-pmHD.mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2014.2160p.UHD.BluRay.X265-IAMABLE.mkv", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2014.2160p.BDRip.AAC.7.1.HDR10.x265.10bit-Markll", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.1956.German.DL.2160p.HDR.UHDBDRip.h266-GROUP", qualityExpectation{9, 2160, 0, false}},
		{"Movie.Title.2021.4K.HDR.2160P.UHDBDRip.HEVC-10bit.GROUP", qualityExpectation{9, 2160, 0, false}},
	}, assertQuality)
}

func TestParsesBluray576pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_bluray576p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Name.2004.576p.BDRip.x264-HANDJOB", qualityExpectation{9, 576, 0, false}},
		{"Movie.Title.S01E05.576p.BluRay.DD5.1.x264-HiSD", qualityExpectation{9, 576, 0, false}},
	}, assertQuality)
}

func TestParsesRemux720pAsBluray720pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_remux720p_as_bluray720p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.1993.720p.BluRay.REMUX.AVC.FLAC.2.0-BLURANiUM", qualityExpectation{9, 720, 0, false}},
	}, assertQuality)
}

func TestParsesRemux1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_remux1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Title.2016.REMUX.1080p.BluRay.AVC.DTS-HD.MA.5.1-iFT", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Name.2008.REMUX.1080p.Bluray.AVC.DTS-HR.MA.5.1-LEGi0N", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Name.2008.BDREMUX.1080p.Bluray.AVC.DTS-HR.MA.5.1-LEGi0N", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Title.M.2008.USA.BluRay.Remux.1080p.MPEG-2.DD.5.1-TDD", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Title.2018.1080p.BluRay.REMUX.MPEG-2.DTS-HD.MA.5.1-EPSiLON", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Title.II.2003.4K.BluRay.Remux.1080p.AVC.DTS-HD.MA.5.1-BMF", qualityExpectation{9, 1080, 5, false}},
		{"Movie Title 2022 (BDRemux 1080p HEVC FLAC) [Netaro]", qualityExpectation{9, 1080, 5, false}},
		{"[Vodes] Movie Title - Other Title (2020) [BDRemux 1080p HEVC Dual-Audio]", qualityExpectation{9, 1080, 5, false}},
		{"This.Wonderful.Movie.1991.German.ML.1080p.BluRay.AVC-GeRMaNSCeNEGRoUP", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Name.2011.1080p.DD.2.0.AVC.REMUX-FraMeSToR", qualityExpectation{9, 1080, 5, false}},
		{"Movie Name 2018 1080p BluRay Hybrid-REMUX AVC TRUEHD 5.1 Dual Audio-ZR-", qualityExpectation{9, 1080, 5, false}},
		{"Movie.Name.2018.1080p.BluRay.Hybrid-REMUX.AVC.TRUEHD.5.1.Dual.Audio-ZR-", qualityExpectation{9, 1080, 5, false}},
	}, assertQuality)
}

func TestParsesRemux2160pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_remux2160p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Title.2016.REMUX.2160p.BluRay.AVC.DTS-HD.MA.5.1-iFT", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Name.2008.REMUX.2160p.Bluray.AVC.DTS-HR.MA.5.1-LEGi0N", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Title.1980.2160p.UHD.BluRay.Remux.HDR.HEVC.DTS-HD.MA.5.1-PmP.mkv", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Title.2016.T1.UHDRemux.2160p.HEVC.Dual.AC3.5.1-TrueHD.5.1.Sub", qualityExpectation{9, 2160, 5, false}},
		{"[Dolby Vision] Movie.Title.S07.MULTi.UHD.BLURAY.REMUX.DV-NoTag", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Name.2020.German.UHDBD.2160p.HDR10.HEVC.EAC3.DL.Remux-pmHD.mkv", qualityExpectation{9, 2160, 5, false}},
		{"Movie Name (2021) [Remux-2160p x265 HDR 10-BIT DTS-HD MA 7.1]-FraMeSToR.mkv", qualityExpectation{9, 2160, 5, false}},
		{"This.Wonderful.Movie.1991.German.ML.2160p.BluRay.HEVC-GeRMaNSCeNEGRoUP", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Name.2011.2160p.DD.2.0.AVC.REMUX-FraMeSToR", qualityExpectation{9, 2160, 5, false}},
		{"Movie Name 2018 2160p BluRay Hybrid-REMUX AVC TRUEHD 5.1 Dual Audio-ZR-", qualityExpectation{9, 2160, 5, false}},
		{"Movie.Name.2018.2160p.BluRay.Hybrid-REMUX.AVC.TRUEHD.5.1.Dual.Audio-ZR-", qualityExpectation{9, 2160, 5, false}},
	}, assertQuality)
}

func TestParsesBrdisk1080pQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_brdisk_1080p_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Title.2013.BDISO", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2005.MULTi.COMPLETE.BLURAY-VLS", qualityExpectation{9, 1080, 4, false}},
		{"Movie Name (2012) Bluray ISO [USENET-TURK]", qualityExpectation{9, 1080, 4, false}},
		{"Movie Name.1993..BD25.ISO", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2012.Bluray.1080p.3D.AVC.DTS-HD.MA.5.1.iso", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.1996.Bluray.ISO", qualityExpectation{9, 1080, 4, false}},
		{"Random.Title.2010.1080p.HD.DVD.AVC.DDP.5.1-GRouP", qualityExpectation{9, 1080, 4, false}},
		{"Movie Title 2005 1080p USA Blu-ray AVC DTS-HD MA 5.1-PTP", qualityExpectation{9, 1080, 4, false}},
		{"Movie Title 2014 1080p Blu-ray AVC DTS-HD MA 5.1-PTP", qualityExpectation{9, 1080, 4, false}},
		{"Movie Title 1976 2160p UHD Blu-ray DTS-HD MA 5.1 DV HDR HEVC-UNTOUCHED", qualityExpectation{9, 1080, 4, false}},
		{"Movie Title 2004 1080p FRA Blu-ray VC-1 TrueHD 5.1-HDBEE", qualityExpectation{9, 1080, 4, false}},
		{"BD25.Movie.Title.1994.1080p.DTS-HD", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.1997.1080p.NL.BD-50", qualityExpectation{9, 1080, 4, false}},
		{"Movie Title 2009 3D BD 2009 UNTOUCHED", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.1982.1080p.HD.DVD.VC-1.DD+.5.1", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2007.1080p.HD.DVD.DD+.AVC", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2008.1080i.XXX.Blu-ray.MPEG-2.LPCM2.0.ISO", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2008.BONUS.GERMAN.SUBBED.COMPLETE.BLURAY", qualityExpectation{9, 1080, 4, false}},
		{"The German 2021 Bluray AVC", qualityExpectation{9, 1080, 4, false}},
		{"German.Only.Movie.2021.French.1080p.BluRay.AVC-UNTAVC", qualityExpectation{9, 1080, 4, false}},
		{"Movie.Title.2008.US.Directors.Cut.UHD.BD66.Blu-ray", qualityExpectation{9, 1080, 4, false}},
		{"Movie.2009.Blu.ray.AVC.DTS.HD.MA.5.1", qualityExpectation{9, 1080, 4, false}},
		{"[BD]Movie.Title.2008.2023.1080p.COMPLETE.BLURAY-RlsGrp", qualityExpectation{9, 1080, 4, false}},
	}, assertQuality)
}

func TestParsesRawQuality(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_raw_quality", []fixtureValue[qualityExpectation]{
		{"Movie.Title.2015.Open.Matte.1080i.HDTV.DD5.1.MPEG2", qualityExpectation{6, 1080, 3, false}},
		{"Movie.Title.2009.1080i.HDTV.AAC2.0.MPEG2-PepelefuF", qualityExpectation{6, 1080, 3, false}},
	}, assertQuality)
}

func TestQualityParse(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.quality_parse", []fixtureValue[qualityExpectation]{
		{"Some.Movie.S02E15", qualityExpectation{0, 0, 0, false}},
		{"Movie Name - 11x11 - Quickie", qualityExpectation{0, 0, 0, false}},
		{"Movie.Name.S01E01.webm", qualityExpectation{0, 0, 0, false}},
		{"Movie.Title.S01E01.The.Web.MT-dd", qualityExpectation{0, 0, 0, false}},
	}, assertQuality)
}

func TestParsesQualityFromOtherSource(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_parse_quality_from_other_source", []fixtureValue[qualityExpectation]{
		{"SD TV", qualityExpectation{6, 480, 0, false}},
		{"SD DVD", qualityExpectation{5, 0, 0, false}},
		{"480p WEB-DL", qualityExpectation{7, 480, 0, false}},
		{"HD TV", qualityExpectation{6, 720, 0, false}},
		{"1080p HD TV", qualityExpectation{6, 1080, 0, false}},
		{"2160p HD TV", qualityExpectation{6, 2160, 0, false}},
		{"720p WEB-DL", qualityExpectation{7, 720, 0, false}},
		{"1080p WEB-DL", qualityExpectation{7, 1080, 0, false}},
		{"2160p WEB-DL", qualityExpectation{7, 2160, 0, false}},
		{"720p BluRay", qualityExpectation{9, 720, 0, false}},
		{"1080p BluRay", qualityExpectation{9, 1080, 0, false}},
		{"2160p BluRay", qualityExpectation{9, 2160, 0, false}},
		{"1080p Remux", qualityExpectation{9, 1080, 5, false}},
		{"2160p Remux", qualityExpectation{9, 2160, 5, false}},
	}, assertOtherSource)
}

func TestParsesFullQualityFromName(t *testing.T) {
	runFixtureInputs(t, "QualityParserFixture.should_parse_full_quality_from_name", []string{
		"Movie - 2018 [HDTV-1080p]",
		"Movie.Title.S10E09.Eddie.Murphy.The.Honeydrippers.1080i.UPSCALE.HDTV.DD5.1.MPEG2-zebra",
		"Movie.Title.2018.Bluray720p",
		"Movie.Title.2018.Bluray1080p",
		"Movie.Title.2018.Bluray2160p",
		"Movie.Title.2018.848x480.dvd",
		"Movie.Title.2018.848x480.Bluray",
		"Movie.Title.2018.1280x720.Bluray",
		"Movie.Title.2018.1920x1080.Bluray",
	}, assertQualityDetection(1, 1))
}

func TestParsesResolutionFromName(t *testing.T) {
	runFixtureInputs(t, "QualityParserFixture.should_parse_resolution_from_name", []string{
		"Movie.Title.2018.848x480",
		"Movie.Title.2018.1280x720",
		"Movie.Title.2018.1920x1080",
	}, assertQualityDetection(0, 1))
}

func TestParsesSourceFromName(t *testing.T) {
	runFixtureInputs(t, "QualityParserFixture.should_parse_source_from_name", []string{
		"Movie.Title.2011.S02E01.WS.PDTV.x264-REPACK-TLA",
		"Movie.Title.S01E01.Bluray",
		"Movie.Title.S01E01.HD.TV",
		"Movie.Title.S01E01.SD.TV",
	}, assertQualityDetection(1, 0))
}

func TestParsesQualityFromExtension(t *testing.T) {
	runFixtureInputs(t, "QualityParserFixture.should_parse_quality_from_extension", []string{
		"Movie.Title.S01E02.Chained.Heat.mkv",
		"Movie Name - S01E01 - Title.avi",
		"Movie.Title..9x18.sunshine_days.avi",
		"[CR] Movie Title - 004 [48CE2D0F].avi",
	}, assertQualityDetection(2, 2))
}

func TestParsesResolutionFromNameAndSourceFromExtension(t *testing.T) {
	runFixtureInputs(t, "QualityParserFixture.should_parse_resolution_from_name_and_source_from_extension", []string{
		"Movie.Name.S01E02.Chained.Heat.1080p.mkv",
		"Movie Name - S01E01 - Title.720p.avi",
	}, assertQualityDetection(2, 1))
}

func TestParsesRepackRevision(t *testing.T) {
	runFixtureValues(t, "QualityParserFixture.should_be_able_to_parse_repack", []fixtureValue[Revision]{
		{"Movie Title 2018 REPACK 720p HDTV x264 aAF", Revision{Version: 2, IsRepack: true}},
		{"Movie.Title.2018.REPACK.720p.HDTV.x264-aAF", Revision{Version: 2, IsRepack: true}},
		{"Movie.Title.2018.REPACK2.720p.HDTV.x264-aAF", Revision{Version: 3, IsRepack: true}},
		{"Movie.Title.2018.PROPER.720p.HDTV.x264-aAF", Revision{Version: 2, IsRepack: false}},
		{"Movie.Title.2018.RERIP.720p.BluRay.x264-DEMAND", Revision{Version: 2, IsRepack: true}},
		{"Movie.Title.2018.RERIP2.720p.BluRay.x264-DEMAND", Revision{Version: 3, IsRepack: true}},
	}, qualityValue(func(q QualityModel) Revision { return q.Revision }))
}
