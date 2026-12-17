package subtitles

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func TestStripHearingImpairedRetainsDialogueAndTimings(t *testing.T) {
	texts := []string{
		"[DOOR SLAMS]", "<i>[music playing]</i>", "♪ ♪", "JOHN: Get down!",
		"- (gasps)\n- JOHN: Who's there?", "I (sort of) know", "♪ Hey Jude ♪",
		`<font color="red"><i>[noise]</i></font><b>ÉVA</b>: <u>Keep me</u> [aside]`,
		"Calling [on [radio]]now", "A: and John: are not speaker labels", "(first) and (last)",
		"<i>[hiss]\n- Still italic</i>", "<b>-</b>\n[only noise]", "Next",
		"- JOHN: Get down!\n- ANNE-MARIE: I'm down!",
	}
	cues := make([]transcoding.Cue, len(texts))
	for index, text := range texts {
		start := time.Duration(index+1) * time.Second
		cues[index] = transcoding.Cue{Number: index + 20, Start: start, End: start + time.Second, Text: text}
	}
	want := []transcoding.Cue{
		{Number: 1, Start: 4 * time.Second, End: 5 * time.Second, Text: "Get down!"},
		{Number: 2, Start: 5 * time.Second, End: 6 * time.Second, Text: "Who's there?"},
		{Number: 3, Start: 6 * time.Second, End: 7 * time.Second, Text: "I (sort of) know"},
		{Number: 4, Start: 7 * time.Second, End: 8 * time.Second, Text: "♪ Hey Jude ♪"},
		{Number: 5, Start: 8 * time.Second, End: 9 * time.Second, Text: "<u>Keep me</u>"},
		{Number: 6, Start: 9 * time.Second, End: 10 * time.Second, Text: "Calling now"},
		{Number: 7, Start: 10 * time.Second, End: 11 * time.Second, Text: "A: and John: are not speaker labels"},
		{Number: 8, Start: 11 * time.Second, End: 12 * time.Second, Text: "(first) and (last)"},
		{Number: 9, Start: 12 * time.Second, End: 13 * time.Second, Text: "<i>Still italic</i>"},
		{Number: 10, Start: 14 * time.Second, End: 15 * time.Second, Text: "Next"},
		{Number: 11, Start: 15 * time.Second, End: 16 * time.Second, Text: "- Get down!\n- I'm down!"},
	}
	got, err := transcoding.ParseSRT(StripHearingImpaired(transcoding.FormatSRT(cues)))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("stripped cues = %+v, %v; want %+v", got, err, want)
	}
}

func TestStripHearingImpairedPreservesUnchangedBytes(t *testing.T) {
	for _, srt := range []string{
		"1\r\n00:00:01,000 --> 00:00:02,000\r\n- Plain dialogue",
		"1\n00:00:01,000 --> 00:00:02,000\n[noise]\n\ninvalid final block",
	} {
		input := []byte(srt)
		if got := StripHearingImpaired(input); !bytes.Equal(got, input) {
			t.Errorf("StripHearingImpaired() = %q; want original %q", got, input)
		}
	}
}

func TestStripHearingImpairedReturnsZeroBytesWhenAllCuesAreRemoved(t *testing.T) {
	srt := []byte("1\n00:00:01,000 --> 00:00:02,000\n♫ # ♪\n- (gasps (faintly))\n")
	if got := StripHearingImpaired(srt); len(got) != 0 {
		t.Errorf("StripHearingImpaired() = %q; want zero bytes", got)
	}
}
