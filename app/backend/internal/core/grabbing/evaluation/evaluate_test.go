package evaluation

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

func ptr[T any](verdict T) *T { return &verdict }

func testProfile(t *testing.T, kind parser.MediaKind) *Profile {
	t.Helper()
	profile := &Profile{kind: kind, upgrades: true, cutoffScore: 100, minUpgradeFormatScore: 5}
	if err := profile.loadLadder(`[
		{"name":"Bluray-1080p","allowed":true},
		{"name":"Web","allowed":true,"items":["WEBDL-1080p","WEBRip-1080p"]},
		{"name":"WEBDL-720p","allowed":true},
		{"name":"HDTV-720p","allowed":false}
	]`, "Web"); err != nil {
		t.Fatal(err)
	}
	return profile
}

func offer() Facts {
	return Facts{Parsed: true, Languages: []string{"en"}, Quality: parser.Quality{Name: "WEBDL-1080p", Version: 1}}
}

func TestSeriesSizeUsesAllCoveredEpisodeRuntimes(t *testing.T) {
	profile := testProfile(t, parser.MediaSeries)
	profile.sizes = map[string]sizeDefinition{"WEBDL-1080p": {min: 5, preferred: ptr(8.0), max: ptr(10.0)}}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	episodes := []Episode{{ID: 1, AiredAt: &now, RuntimeMinutes: ptr(int32(45))}, {ID: 3, AiredAt: &now}}
	for _, tc := range []struct {
		name       string
		sizeMiB    int64
		seriesMins *int32
		wantReason ReasonCode
	}{
		{name: "inclusive maximum with series fallback", sizeMiB: 900, seriesMins: ptr(int32(45))},
		{name: "above maximum", sizeMiB: 901, seriesMins: ptr(int32(45)), wantReason: ReasonSizeTooLarge},
		{name: "inclusive minimum", sizeMiB: 450, seriesMins: ptr(int32(45))},
		{name: "below minimum", sizeMiB: 449, seriesMins: ptr(int32(45)), wantReason: ReasonSizeTooSmall},
		{name: "unknown runtime for even one episode", sizeMiB: 500, wantReason: ReasonRuntimeUnknown},
		{name: "unknown size skips runtime check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := offer()
			facts.SizeBytes = tc.sizeMiB << 20
			verdict := profile.Evaluate(Input{Facts: facts, Now: now, OriginalLanguage: "en", RuntimeMinutes: tc.seriesMins, Episodes: episodes})
			if tc.wantReason == "" {
				if !verdict.Eligible() {
					t.Fatalf("unexpected rejection: %+v", verdict.Reasons)
				}
				return
			}
			if verdict.Eligible() || len(verdict.Reasons) != 1 || verdict.Reasons[0].Code != tc.wantReason {
				t.Fatalf("verdict = %+v; want only %q", verdict, tc.wantReason)
			}
		})
	}
}

func TestEligibilityReportsIndependentGates(t *testing.T) {
	profile := testProfile(t, parser.MediaSeries)
	profile.minScore = 10
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	facts := offer()
	facts.Languages = []string{"fr"}
	facts.Quality.Name = "HDTV-720p"
	facts.SizeBytes = 1 << 30 // no definition: skip size even without runtimes
	verdict := profile.Evaluate(Input{Facts: facts, Now: now, OriginalLanguage: "en", Blocklisted: true, Episodes: []Episode{
		{ID: 1, AiredAt: &now},
		{ID: 2, Reserved: true},
		{ID: 3, AiredAt: ptr(now.Add(time.Second))},
	}})
	want := []Reason{
		{Code: ReasonQualityNotAllowed},
		{Code: ReasonScoreBelowMinimum},
		{Code: ReasonNotOriginalAudio},
		{Code: ReasonBlocklisted},
		{Code: ReasonUnaired, EpisodeID: 2},
		{Code: ReasonReserved, EpisodeID: 2},
		{Code: ReasonUnaired, EpisodeID: 3},
	}
	if verdict.Eligible() || verdict.QualityAllowed || !verdict.Score.Known || len(verdict.Reasons) != len(want) || slices.ContainsFunc(want, func(reason Reason) bool { return !slices.Contains(verdict.Reasons, reason) }) {
		t.Fatalf("verdict = %+v, want a known score with rejections %+v", verdict, want)
	}
}

func TestExistingFileUpgradeUsesOnlyProfileRules(t *testing.T) {
	for _, tc := range []struct {
		name, oldQuality, newQuality string
		oldRevision, newRevision     int
		step, cutoffScore            int32
		disabled, wantUpgrade        bool
	}{
		{name: "score delta equals step", step: 5, wantUpgrade: true},
		{name: "score delta below step", step: 6},
		{name: "old score equals cutoff", step: 5, cutoffScore: 25},
		{name: "quality upgrade below cutoff ignores score step", oldQuality: "WEBDL-720p", step: 99, wantUpgrade: true},
		{name: "quality upgrade at cutoff cannot replace", newQuality: "Bluray-1080p", step: 5},
		{name: "quality downgrade cannot replace", oldQuality: "Bluray-1080p", step: 5},
		{name: "unranked existing quality cannot be compared", oldQuality: "DVD", step: 5},
		{name: "better revision of same quality bypasses score cutoff", newRevision: 2, step: 99, cutoffScore: 25, wantUpgrade: true},
		{name: "lower revision of same quality vetoes score upgrade", oldRevision: 2, step: 5},
		{name: "alternate quality in group uses score despite lower revision", oldQuality: "WEBRip-1080p", oldRevision: 2, step: 5, wantUpgrade: true},
		{name: "alternate quality in group cannot upgrade only by revision", oldQuality: "WEBRip-1080p", newRevision: 2, step: 6},
		{name: "upgrades disabled", step: 5, disabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := testProfile(t, parser.MediaMovie)
			profile.upgrades = !tc.disabled
			profile.minUpgradeFormatScore = tc.step
			if tc.cutoffScore != 0 {
				profile.cutoffScore = tc.cutoffScore
			}
			addFormat(t, profile, "Existing", 25, `[{"implementation":"ReleaseTitleSpecification","fields":{"value":"old"}}]`)
			addFormat(t, profile, "Offer", 30, `[{"implementation":"ReleaseTitleSpecification","fields":{"value":"new"}}]`)
			old, proposed := offer(), offer()
			old.Title, proposed.Title = "old release", "new release"
			old.SizeBytes, proposed.SizeBytes = 1<<20, 32<<30
			if tc.oldQuality != "" {
				old.Quality.Name = tc.oldQuality
			}
			if tc.newQuality != "" {
				proposed.Quality.Name = tc.newQuality
			}
			old.Quality.Version, proposed.Quality.Version = max(1, tc.oldRevision), max(1, tc.newRevision)
			verdict := profile.Evaluate(Input{Facts: proposed, OriginalLanguage: "en", File: &ExistingFile{ID: 42, Facts: old}})
			if verdict.Eligible() != tc.wantUpgrade || !tc.wantUpgrade && !slices.Equal(verdict.Reasons, []Reason{{Code: ReasonNotUpgrade, FileID: 42}}) {
				t.Fatalf("verdict = %+v, want upgrade = %t", verdict, tc.wantUpgrade)
			}
		})
	}
}

func TestEveryDistinctCoveredFileMustUpgrade(t *testing.T) {
	profile := testProfile(t, parser.MediaSeries)
	profile.minUpgradeFormatScore = 0 // still requires a positive increase
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	lowerQuality := offer()
	lowerQuality.Quality.Name = "WEBDL-720p"
	addFormat(t, profile, "Bounded", 10, `[{"implementation":"ReleaseTitleSpecification","fields":{"value":"^(a|aa)+$"}}]`)
	shared := &ExistingFile{ID: 42, Facts: offer()}
	shared.Facts.Title = strings.Repeat("a", 160) + "!"
	verdict := profile.Evaluate(Input{Facts: offer(), Now: now, OriginalLanguage: "en", Episodes: []Episode{
		{ID: 1, AiredAt: &now, File: &ExistingFile{ID: 41, Facts: lowerQuality}},
		{ID: 3, AiredAt: &now, File: shared},
		{ID: 4, AiredAt: &now, File: shared},
	}})
	if verdict.Eligible() || !slices.Equal(verdict.Reasons, []Reason{{Code: ReasonNotUpgrade, FileID: 42}}) {
		t.Fatalf("verdict = %+v, want one rejection for the non-upgradeable shared file", verdict)
	}
	if len(verdict.Score.Issues) != 1 || verdict.Score.Issues[0].FileID != 42 {
		t.Fatalf("issues = %+v, want a single regex issue attributed to the shared file", verdict.Score.Issues)
	}
}
