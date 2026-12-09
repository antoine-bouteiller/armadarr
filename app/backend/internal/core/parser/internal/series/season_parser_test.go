package series

import (
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser/internal/rx"
)

func TestParseFullSeasonRelease(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		title     string
		season    int
	}{
		{"30.Series.Season.04.HDTV.XviD-DIMENSION", "30 Series", 4},
		{"Sonarr.and.Series.S02.720p.x264-DIMENSION", "Sonarr and Series", 2},
		{"The.Series.US.S03.720p.x264-DIMENSION", "The Series US", 3},
		{"Series.of.Sonarr.S03.720p.BluRay-CLUE\\REWARD", "Series of Sonarr", 3},
		{"Series Time S02 720p HDTV x264 CRON", "Series Time", 2},
		{"Series.2021.S04.iNTERNAL.DVDRip.XviD-VCDVaULT", "Series 2021", 4},
		{"Series Five 0 S01 720p WEB DL DD5 1 H 264 NT", "Series Five 0", 1},
		{"30 Series S03 WS PDTV XviD FUtV", "30 Series", 3},
		{"The Series Season 4 WS PDTV XviD FUtV", "The Series", 4},
		{"Series Season 1 720p WEB DL DD 5 1 h264 TjHD", "Series", 1},
		{"The Series Season4 WS PDTV XviD FUtV", "The Series", 4},
		{"Series S 01 720p WEB DL DD 5 1 h264 TjHD", "Series", 1},
		{"Series Confidential   Season 3", "Series Confidential", 3},
		{"Series.S01.720p.WEBDL.DD5.1.H.264-NTb", "Series", 1},
		{"Series.Makes.It.Right.S02.720p.HDTV.AAC5.1.x265-NOGRP", "Series Makes It Right", 2},
		{"Series Title S01 4K 2160p WEB-DL x265-GRP", "Series Title", 1},
		{"Series Title S01 S01 4K 2160p WEB-DL x265-GRP", "Series Title", 1},
		{"Series Title S01 2K WEB-DL x265-GRP", "Series Title", 1},
		{"Series 10K Title S01 WEB-DL x265-GRP", "Series 10K Title", 1},
		{"My.Series.S2014.720p.HDTV.x264-ME", "My Series", 2014},
		{"Series.Saison3.VOSTFR.HDTV.XviD-NOTAG", "Series", 3},
		{"Series.SAISON.1.VFQ.PDTV.H264-ACC-ROLLED", "Series", 1},
		{"Series Title - Series 1 (1970) DivX", "Series Title", 1},
		{"SeriesTitle.S03.540p.AMZN.WEB-DL.DD+2.0.x264-RTN", "SeriesTitle", 3},
		{"Series.Title.S01.576p.BluRay.DD5.1.x264-HiSD", "Series Title", 1},
		{"Series.Stagione.3.HDTV.XviD-NOTAG", "Series", 3},
		{"Series.Stagione.3.HDTV.XviD-NOTAG", "Series", 3},
		{"Series No More S01 2023 1080p WEB-DL AVC AC3 2.0 Dual Audio -ZR-", "Series No More", 1},
		{"Series Title / S1E1-8 of 8 [2024, WEB-DL 1080p] + Original + RUS", "Series Title", 1},
		{"Series Title / S2E1-16 of 16 [2022, WEB-DL] RUS", "Series Title", 2},
		{"[hchcsen] Mobile Series 00 S01 [BD Remux Dual Audio 1080p AVC 2xFLAC] (Kidou Senshi Gundam 00 Season 1)", "Mobile Series 00", 1},
		{"[HorribleRips] Mobile Series 00 S1 [1080p]", "Mobile Series 00", 1},
		{"[Zoombie] Series 100: Bucket List S01 [Web][MKV][h265 10-bit][1080p][AC3 2.0][Softsubs (Zoombie)]", "Series 100: Bucket List", 1},
		{"[GROUP] Series: Title (2023) (Season 1) [BDRip] [1080p Dual Audio HEVC 10 bits DDP] (serie) (Batch)", "Series: Title (2023)", 1},
		{"[GROUP] Series: Title (2023) (Season 1) [BDRip] [1080p Dual Audio HEVC 10-bits DDP] (serie) (Batch)", "Series: Title (2023)", 1},
		{"[GROUP] Series: Title (2023) (Season 1) [BDRip] [1080p Dual Audio HEVC 10-bit DDP] (serie) (Batch)", "Series: Title (2023)", 1},
		{"Seriesless (2016/S01/WEB-DL/1080p/AC3 5.1/DUAL/SUB)", "Seriesless (2016)", 1},
		{"Series (1994) - Temporada 10", "Series (1994)", 10},
		{"Series S01 1080p HMAX WEB-DL DD+ 5.1 H.265", "Series", 1},
		{"Series S01 1440p HMAX WEB-DL DD+ 5.1 H.265", "Series", 1},
		{"[Judas] Series E (Series J) (Season 04) [1080p][HEVC x265 10bit][Dual-Audio][Multi-Subs] (Batch)", "Series E (Series J)", 4},
		{"1234 [Sezon 3] [1080p] [NF] [WEB-DL] [H264] [DDP5.1.Atmos-K83] [Serial Polski]", "1234", 3},
		{"1234 [Season 3] [1080p] [NF] [WEB-DL] [H264] [DDP5.1.Atmos-K83] [Serial Polski]", "1234", 3},
		{"1234 (2026) (S03) [MULTi] [1080p] [NF] [WEB-DL] [H.264] [DD5.1-RX] [Serial polski]", "1234 (2026)", 3},
	} {
		runFixture(t, "SeasonParserFixture.should_parse_full_season_release", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{tc.season})
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, true)
		})
	}
}

func TestParseSeasonExtras(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		title     string
		season    int
	}{
		{"Acropolis Series S05 EXTRAS DVDRip XviD RUNNER", "Acropolis Series", 5},
		{"Punky Series S01 EXTRAS DVDRip XviD RUNNER", "Punky Series", 1},
		{"Instant Series S03 EXTRAS DVDRip XviD OSiTV", "Instant Series", 3},
		{"The.Series.S03.Extras.01.Deleted.Scenes.720p", "The Series", 3},
		{"The.Series.S03.Extras.02.720p", "The Series", 3},
	} {
		runFixture(t, "SeasonParserFixture.should_parse_season_extras", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{tc.season})
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, true)
			wantEqual(check, "IsSeasonExtra", result.IsSeasonExtra, true)
		})
	}
}

func TestParseSeasonSubpack(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		title     string
		season    int
	}{
		{"Series.to.Me.S03.SUBPACK.DVDRip.XviD-REWARD", "Series to Me", 3},
		{"The.Series.S02.SUBPACK.DVDRip.XviD-REWARD", "The Series", 2},
		{"Series.S11.SUBPACK.DVDRip.XviD-REWARD", "Series", 11},
	} {
		runFixture(t, "SeasonParserFixture.should_parse_season_subpack", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{tc.season})
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, true)
			wantEqual(check, "IsSeasonExtra", result.IsSeasonExtra, true)
		})
	}
}

func TestParsePartialSeasonRelease(t *testing.T) {
	for _, tc := range []struct {
		postTitle  string
		title      string
		season     int
		seasonPart int
	}{
		{"The.Series.2016.S02.Part.1.1080p.NF.WEBRip.DD5.1.x264-NTb", "The Series 2016", 2, 1},
		{"The.Series.S07.Vol.1.1080p.NF.WEBRip.DD5.1.x264-NTb", "The Series", 7, 1},
		{"The.Series.S06.P1.1080p.Blu-Ray.10-Bit.Dual-Audio.TrueHD.x265-iAHD", "The Series", 6, 1},
		{"[Group] Series Title S03 - Vol.02 [BD 1080p FLAC]", "Series Title", 3, 2},
		{"[Group] Series Title S03 Vol.02 [BD 1080p FLAC]", "Series Title", 3, 2},
		{"[Group] Series Title S03 Part 2 [1080p]", "Series Title", 3, 2},
	} {
		runFixture(t, "SeasonParserFixture.should_parse_partial_season_release", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, []int{tc.season})
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, false)
			wantEqual(check, "IsPartialSeason", result.IsPartialSeason, true)
			wantEqual(check, "SeasonPart", result.SeasonPart, tc.seasonPart)
		})
	}
}

func TestParseMultiSeasonRelease(t *testing.T) {
	for _, tc := range []struct {
		postTitle       string
		title           string
		expectedSeasons []int
	}{
		{"The Series S01-05 WS BDRip X264-REWARD-No Rars", "The Series", []int{1, 2, 3, 4, 5}},
		{"Series.Title.S01-S09.1080p.AMZN.WEB-DL.DDP2.0.H.264-NTb", "Series Title", []int{1, 2, 3, 4, 5, 6, 7, 8, 9}},
		{"Series Title S01 - S07 BluRay 1080p x264 REPACK -SacReD", "Series Title", []int{1, 2, 3, 4, 5, 6, 7}},
		{"Series Title Season 01-07 BluRay 1080p x264 REPACK -SacReD", "Series Title", []int{1, 2, 3, 4, 5, 6, 7}},
		{"Series Title Season 01 - Season 07 BluRay 1080p x264 REPACK -SacReD", "Series Title", []int{1, 2, 3, 4, 5, 6, 7}},
		{"Series Title Complete Series S01 S04 (1080p BluRay x265 HEVC 10bit AAC 5.1 Vyndros)", "Series Title", []int{1, 2, 3, 4}},
		{"Series Title S01 S04 (1080p BluRay x265 HEVC 10bit AAC 5.1 Vyndros)", "Series Title", []int{1, 2, 3, 4}},
		{"Series Title S01 04 (1080p BluRay x265 HEVC 10bit AAC 5.1 Vyndros)", "Series Title", []int{1, 2, 3, 4}},
		{"Series Title S01 S02 S03 S04", "Series Title", []int{1, 2, 3, 4}},
		{"Series Title S01 S03 S04", "Series Title", []int{1, 3, 4}},
		{"Series Title S01 S04", "Series Title", []int{1, 2, 3, 4}},
		{"[Group] Series Title S01-04 (BD 1080p) [Dual Audio]", "Series Title", []int{1, 2, 3, 4}},
		{"[Group] Series Title S01-S04 (BD 1080p)", "Series Title", []int{1, 2, 3, 4}},
		{"Series Title S01-S03 4K 2160p WEB-DL x265-GRP", "Series Title", []int{1, 2, 3}},
	} {
		runFixture(t, "SeasonParserFixture.should_parse_multi_season_release", tc.postTitle, func(check *fixtureCheck) {
			result := fixtureTitle(check, tc.postTitle)
			wantEqual(check, "SeriesTitle", result.SeriesTitle, tc.title)
			wantEqual(check, "EpisodeNumbers", len(result.EpisodeNumbers), 0)
			wantEqual(check, "AbsoluteEpisodeNumbers", len(result.AbsoluteEpisodeNumbers), 0)
			wantEqual(check, "FullSeason", result.FullSeason, true)
			wantEqual(check, "IsPartialSeason", result.IsPartialSeason, false)
			wantEqual(check, "IsMultiSeason", result.isMultiSeason(), true)
			wantSlice(check, "SeasonNumbers", result.SeasonNumbers, tc.expectedSeasons)
		})
	}
}

func TestParseQualifiedSeasonList(t *testing.T) {
	for _, tc := range []struct {
		qualifier string
		part      int
	}{
		{"EXTRAS", 0},
		{"[EXTRAS]", 0},
		{"(SUBPACK)", 0},
		{"Part.1", 1},
		{"[Vol.2]", 2},
		{"(Part.3)", 3},
	} {
		t.Run(tc.qualifier, func(t *testing.T) {
			name := "Show.S01+S03." + tc.qualifier + ".1080p.BluRay.x264-GRP"
			got, ok := ParseTitle(rx.NewSession(), name)
			if !ok || !slices.Equal(got.SeasonNumbers, []int{1, 3}) || got.FullSeason ||
				got.IsSeasonExtra != (tc.part == 0) || got.IsPartialSeason != (tc.part != 0) || got.SeasonPart != tc.part {
				t.Fatalf("got %+v, %v; want seasons [1 3] with qualifier %q and no full season", got, ok, tc.qualifier)
			}
		})
	}
}

func TestNotBeMultiSeasonForASingleSeasonRelease(t *testing.T) {
	for _, tc := range []struct {
		postTitle string
		season    int
	}{
		{"30.Series.Season.04.HDTV.XviD-DIMENSION", 4},
		{"Sonarr.and.Series.S02.720p.x264-DIMENSION", 2},
		{"[Group] Series Title S02 [1080p]", 2},
		{"[Group] Series Title 2 S01 [BD 1080p]", 1},
	} {
		runFixture(t, "SeasonParserFixture.should_not_be_multi_season_for_a_single_season_release", tc.postTitle, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.postTitle)
			wantEqual(f, "IsMultiSeason", result.isMultiSeason(), false)
			wantSlice(f, "SeasonNumbers", result.SeasonNumbers, []int{tc.season})
		})
	}
}

func TestNotParseSeasonFolders(t *testing.T) {
	runFixture(t, "SeasonParserFixture.should_not_parse_season_folders", "Season 3", func(f *fixtureCheck) {
		_, ok := ParseTitle(f.s, "Season 3")
		wantEqual(f, "parse success", ok, false)
	})
}
