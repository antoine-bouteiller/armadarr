package series

import (
	"testing"
)

func TestParseSourceFromName(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Series.Title.2011.S02E01.WS.PDTV.x264-REPACK-TLA"},
		{"Series.Title.S01E01.Bluray"},
		{"Series.Title.S01E01.HD.TV"},
		{"Series.Title.S01E01.SD.TV"},
	} {
		runFixture(t, "QualityParserFixture.should_parse_source_from_name", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "SourceDetectionSource", result.sourceDetection, detectionName)
			wantEqual(f, "ResolutionDetectionSource", result.resolutionDetection, detectionUnknown)
		})
	}
}

func TestQualityParserParseQualityFromExtension(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Series.Title.S01E02.Chained.Heat.mkv"},
		{"Series - S01E01 - Title.avi"},
		{"Series.Title.9x18.sunshine_days.avi"},
		{"[CR] Series Title - 004 [48CE2D0F].avi"},
	} {
		runFixture(t, "QualityParserFixture.should_parse_quality_from_extension", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "SourceDetectionSource", result.sourceDetection, detectionExtension)
			wantEqual(f, "ResolutionDetectionSource", result.resolutionDetection, detectionExtension)
		})
	}
}

func TestParseResolutionFromNameAndSourceFromExtension(t *testing.T) {
	for _, tc := range []struct {
		title string
	}{
		{"Series.Title.S01E02.Chained.Heat.1080p.mkv"},
		{"Series - S01E01 - Title.720p.avi"},
	} {
		runFixture(t, "QualityParserFixture.should_parse_resolution_from_name_and_source_from_extension", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "SourceDetectionSource", result.sourceDetection, detectionExtension)
			wantEqual(f, "ResolutionDetectionSource", result.resolutionDetection, detectionName)
		})
	}
}

func TestQualityParserBeAbleToParseRepack(t *testing.T) {
	for _, tc := range []struct {
		title    string
		isRepack bool
		version  int
	}{
		{"Series Title S04E87 REPACK 720p HDTV x264 aAF", true, 2},
		{"Series.Title.S04E87.REPACK.720p.HDTV.x264-aAF", true, 2},
		{"Series.Title.S04E87.REPACK2.720p.HDTV.x264-aAF", true, 3},
		{"Series.Title.S04E87.PROPER.720p.HDTV.x264-aAF", false, 2},
		{"Series.Title.S01E07.RERIP.720p.BluRay.x264-DEMAND", true, 2},
		{"Series.Title.S01E07.RERIP2.720p.BluRay.x264-DEMAND", true, 3},
	} {
		runFixture(t, "QualityParserFixture.should_be_able_to_parse_repack", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "Revision.Version", result.Revision.Version, tc.version)
			wantEqual(f, "Revision.IsRepack", result.Revision.IsRepack, tc.isRepack)
		})
	}
}

func TestBeAbleToParseAnimeVersion(t *testing.T) {
	for _, tc := range []struct {
		title   string
		version int
	}{
		{"[MTBB] Series Title - S02E02 - 027 - Episode Title [WEBDL-1080p v2][x264][AAC]", 2},
	} {
		runFixture(t, "QualityParserFixture.should_be_able_to_parse_anime_version", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "Revision.Version", result.Revision.Version, tc.version)
		})
	}
}
