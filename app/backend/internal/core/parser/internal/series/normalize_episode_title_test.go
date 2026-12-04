package series

import (
	"testing"
)

func TestNormalizeEpisodeTitle(t *testing.T) {
	for _, tc := range []struct {
		input    string
		expected string
	}{
		{"Episode Title", "episode title"},
		{"A.B,C;", "a b c"},
		{"Episode  Title", "episode title"},
		{"French Title (1)", "french title"},
		{"Series.Title.S01.Special.Episode.Title.720p.HDTV.x264-Sonarr", "episode title"},
		{"Series.Title.S01E00.Episode.Title.720p.HDTV.x264-Sonarr", "episode title"},
	} {
		runFixture(t, "NormalizeEpisodeTitleFixture.should_normalize_episode_title", tc.input, func(f *fixtureCheck) {
			result := normalizeEpisodeTitle(f.s, tc.input)
			wantEqual(f, "result", result, tc.expected)
		})
	}
}
