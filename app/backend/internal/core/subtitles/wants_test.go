package subtitles

import (
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestWantedExpiresOnlyNativeForcedAtSevenDays(t *testing.T) {
	languages := library.Languages{Native: "fr", Foreign: "en"}
	added := time.Date(2026, 3, 26, 10, 0, 0, 0, time.UTC)
	expiry := added.Add(168 * time.Hour)
	for _, tc := range []struct {
		original string
		at       time.Time
		expected []Want
	}{
		{"fr", expiry.Add(-time.Second), []Want{{Language: "fr", Forced: true}}},
		{"fr", expiry, nil},
		{"ja", expiry, []Want{{Language: "en"}, {Language: "fr"}}},
	} {
		if got := Wanted(languages, tc.original, added, tc.at); !slices.Equal(got, tc.expected) {
			t.Errorf("%s at %s: wants %v, expected %v", tc.original, tc.at, got, tc.expected)
		}
	}
}

func TestMissingUsesLanguageAndForcedStateOnlyForUsableSubtitles(t *testing.T) {
	full, forced := Want{Language: "en"}, Want{Language: "fr", Forced: true}
	wants := []Want{full, forced}
	for _, tc := range []struct {
		name     string
		snapshot *ffprobe.Snapshot
		files    []library.SubtitleFile
		expected []Want
	}{
		{"unprobed", nil, nil, nil},
		{"wrong tracks", &ffprobe.Snapshot{Tracks: []ffprobe.Track{{Kind: "audio", Language: "eng"}, {Kind: "subtitle", Language: "und"}, {Kind: "subtitle", Language: "fra"}}}, []library.SubtitleFile{{Language: "en", Forced: true}}, wants},
		{"embedded", &ffprobe.Snapshot{Tracks: []ffprobe.Track{{Kind: "subtitle", Language: "eng"}, {Kind: "subtitle", Language: "fre", Forced: true}}}, nil, nil},
		{"hearing impaired", &ffprobe.Snapshot{}, []library.SubtitleFile{{Language: "en", HearingImpaired: true}}, []Want{forced}},
		{"invalid and inconclusive", &ffprobe.Snapshot{}, []library.SubtitleFile{{Language: "en", Verdict: "invalid"}, {Language: "fr", Forced: true, Verdict: "inconclusive"}}, []Want{full}},
	} {
		if got := Missing(wants, tc.snapshot, tc.files); !slices.Equal(got, tc.expected) {
			t.Errorf("%s: missing %v, expected %v", tc.name, got, tc.expected)
		}
	}
}

func TestWantedAsksForeignTitlesForOneFullSubtitleWhenLanguagesMatch(t *testing.T) {
	now := time.Date(2026, 3, 26, 10, 0, 0, 0, time.UTC)
	if got := Wanted(library.Languages{Native: "en", Foreign: "en"}, "ja", now, now); !slices.Equal(got, []Want{{Language: "en"}}) {
		t.Errorf("wants %v, expected [{en false}]", got)
	}
}
