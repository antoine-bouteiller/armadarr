package series

import (
	"testing"
)

func TestParseSubGroupFromTitleAsReleaseGroup(t *testing.T) {
	for _, tc := range []struct {
		title    string
		expected string
	}{
		{"[GHOST][1080p] Series - 25 [BD HEVC 10bit Dual Audio AC3][AE0ADDBA]", "GHOST"},
	} {
		runFixture(t, "SubGroupParserFixture.should_parse_sub_group_from_title_as_release_group", tc.title, func(f *fixtureCheck) {
			result := fixtureTitle(f, tc.title)
			wantEqual(f, "ReleaseGroup", result.ReleaseGroup, tc.expected)
		})
	}
}
