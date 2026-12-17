package transcoding

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSubRipPreservesCueText(t *testing.T) {
	input := "\uFEFF7\r\n100:02:03,004 --> 100:02:03,004 X1:1 X2:2 Y1:3 Y2:4\r\n  <i>First</i>  \r\n\tSecond\r\n\r\n0\r\n00:00:01,250 --> 00:00:02,500\r\nLast"
	want := []Cue{
		{Number: 7, Start: 100*time.Hour + 2*time.Minute + 3004*time.Millisecond, End: 100*time.Hour + 2*time.Minute + 3004*time.Millisecond, Text: "  <i>First</i>  \n\tSecond"},
		{Number: 0, Start: 1250 * time.Millisecond, End: 2500 * time.Millisecond, Text: "Last"},
	}
	cues, err := ParseSRT([]byte(input))
	if err != nil || !slices.Equal(cues, want) {
		t.Fatalf("ParseSRT() = %+v, %v; want %+v", cues, err, want)
	}
	formatted := "7\n100:02:03,004 --> 100:02:03,004\n  <i>First</i>  \n\tSecond\n\n0\n00:00:01,250 --> 00:00:02,500\nLast\n\n"
	if got := string(FormatSRT(cues)); got != formatted {
		t.Fatalf("FormatSRT() = %q; want %q", got, formatted)
	}
}

func TestSubRipRejectsIncompleteDocument(t *testing.T) {
	valid := "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n"
	for _, tail := range []string{
		"2", "2\n00:00:03,000 --> 00:00:04,000\n  \n",
		"2\n00:00:03,000 --> 00:00:02,000\nBackwards", "broken",
	} {
		if cues, err := ParseSRT([]byte(valid + tail)); err == nil || len(cues) != 0 {
			t.Errorf("ParseSRT() accepted tail %q: %+v, %v", tail, cues, err)
		}
	}
}

func TestSubRipLegacyScreenTimeSumsOverlappingCues(t *testing.T) {
	input := "1\n00:00:01,000 --> 00:00:04,000\nOne\n\n2\n00:00:02,000 --> 00:00:05,000\nTwo"
	count, screen, err := parseSRT(strings.NewReader(input))
	if err != nil || count != 2 || screen != 6*time.Second {
		t.Fatalf("parseSRT() = (%d, %s, %v); want (2, 6s, nil)", count, screen, err)
	}
}
