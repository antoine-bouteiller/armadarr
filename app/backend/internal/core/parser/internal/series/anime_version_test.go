package series

import (
	"testing"
)

func TestBeAbleToParseRepack(t *testing.T) {
	for _, tc := range []struct {
		title   string
		version int
	}{
		{"Anime Title - S01E01 - (BD 1080p HEVC FLAC) [Dual Audio] [Group]", 1},
		{"Anime Title - S01E01v2 - (BD 1080p HEVC FLAC) [Dual Audio] [Group]", 2},
		{"Anime Title - S01E01 v2 - (BD 1080p HEVC FLAC) [Dual Audio] [Group]", 2},
		{"[SubsPlease] Anime Title - 01 (1080p) [B1F227CF]", 1},
		{"[SubsPlease] Anime Title - 01v2 (1080p) [B1F227CF]", 2},
		{"[SubsPlease] Anime Title - 01 v2 (1080p) [B1F227CF]", 2},
	} {
		runFixture(t, "AnimeVersionFixture.should_be_able_to_parse_repack", tc.title, func(f *fixtureCheck) {
			result := parseQuality(f.s, tc.title)
			wantEqual(f, "Revision.Version", result.Revision.Version, tc.version)
		})
	}
}
