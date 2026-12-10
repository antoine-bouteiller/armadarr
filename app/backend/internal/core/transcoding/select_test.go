package transcoding

import (
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestSelectRanksEligibleStreamsByLanguageAndCodec(t *testing.T) {
	tracks := []ffprobe.Track{
		{Kind: "video", Codec: "h264"},
		{Index: 1, Kind: "video", Codec: "gif"},
		{Index: 2, Kind: "audio", Codec: "aac", Language: "zxx"},
		{Index: 3, Kind: "audio", Codec: "dts", Language: "jpn"},
		{Index: 4, Kind: "audio", Codec: "aac", Language: "und"},
		{Index: 5, Kind: "audio", Codec: "aac", Language: "de", Title: "Commentary"},
		{Index: 6, Kind: "audio", Codec: "dts", Language: "ger"},
		{Index: 8, Kind: "audio", Codec: "eac3", Language: "deu"},
		{Index: 9, Kind: "audio", Codec: "dts", Language: "ita"},
		{Index: 10, Kind: "subtitle", Codec: "ass", Title: "Forced"},
		{Index: 11, Kind: "subtitle", Codec: "mov_text"},
		{Index: 12, Kind: "subtitle", Codec: "subrip", Language: "deu", HearingImpaired: true},
		{Index: 13, Kind: "subtitle", Codec: "ass", Language: "de"},
	}
	plan, err := Select(".mp4", ffprobe.Snapshot{Container: mp4Container, Tracks: tracks}, "ja", library.Languages{Native: "de", Foreign: "it"})
	want := StreamPlan{Rewrite: true, Video: []int{0}, Audio: []AudioMap{{Input: 4, Codec: "copy", Language: "jpn"}, {Input: 8, Codec: "copy", Language: "ger"}, {Input: 9, Codec: "aac", Language: "ita"}}, Subtitles: []SubtitleMap{{11, "it", false, false}, {13, "de", false, false}}}
	if err != nil || !reflect.DeepEqual(plan, want) {
		t.Fatalf("Select = %+v, %v; want %+v", plan, err, want)
	}
}

func TestSelectRejectsNoUsableVideoOrAudio(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		tracks []ffprobe.Track
	}{
		{"video", []ffprobe.Track{{Kind: "video", Codec: "png"}, {Index: 1, Kind: "audio", Codec: "aac", Language: "ger"}}},
		{"audio", []ffprobe.Track{{Kind: "video", Codec: "h264"}, {Index: 1, Kind: "audio", Codec: "aac", Language: "unknown"}, {Index: 2, Kind: "audio", Codec: "ac3", Language: "jpn", Title: "commentary"}}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			_, err := Select(".mkv", ffprobe.Snapshot{Tracks: tc.tracks}, "ja", library.Languages{Native: "de", Foreign: "it"})
			if err == nil || !strings.Contains(err.Error(), tc.kind) {
				t.Fatalf("Select: %v", err)
			}
		})
	}
}
