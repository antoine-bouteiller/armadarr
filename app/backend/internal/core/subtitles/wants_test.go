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

func TestMissingUsesLanguageAndForcedStateOnlyForUsableSidecars(t *testing.T) {
	full, forced := Want{Language: "en"}, Want{Language: "fr", Forced: true}
	wants := []Want{full, forced}
	for _, tc := range []struct {
		name     string
		files    []library.SubtitleFile
		expected []Want
	}{
		{"none", nil, wants},
		{"wrong forced state", []library.SubtitleFile{{Language: "en", Forced: true}}, wants},
		{"hearing impaired", []library.SubtitleFile{{Language: "en", HearingImpaired: true}}, []Want{forced}},
		{"invalid and inconclusive", []library.SubtitleFile{{Language: "en", Verdict: "invalid"}, {Language: "fr", Forced: true, Verdict: "inconclusive"}}, []Want{full}},
	} {
		if got := Missing(wants, tc.files); !slices.Equal(got, tc.expected) {
			t.Errorf("%s: missing %v, expected %v", tc.name, got, tc.expected)
		}
	}
}

func TestOnlyProbedFilesDecidedByTranscodingAreReady(t *testing.T) {
	for _, tc := range []struct {
		name  string
		file  library.MediaFile
		ready bool
	}{
		{"unprobed", library.MediaFile{}, false},
		{"pending", library.MediaFile{Snapshot: &ffprobe.Snapshot{}, TranscodePending: true}, false},
		{"decided", library.MediaFile{Snapshot: &ffprobe.Snapshot{}}, true},
	} {
		if got := Ready(&tc.file); got != tc.ready {
			t.Errorf("%s: ready %v, expected %v", tc.name, got, tc.ready)
		}
	}
}

func TestWantedAsksForeignTitlesForOneFullSubtitleWhenLanguagesMatch(t *testing.T) {
	now := time.Date(2026, 3, 26, 10, 0, 0, 0, time.UTC)
	if got := Wanted(library.Languages{Native: "en", Foreign: "en"}, "ja", now, now); !slices.Equal(got, []Want{{Language: "en"}}) {
		t.Errorf("wants %v, expected [{en false}]", got)
	}
}
