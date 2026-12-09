package evaluation

import (
	"slices"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

func addFormat(t *testing.T, profile *Profile, name string, score int32, specs string) {
	t.Helper()
	f, err := decodeFormat(profile.kind, name, score, specs)
	if err != nil {
		t.Fatal(err)
	}
	profile.formats = append(profile.formats, f)
}

func TestFormatsUseNormalizedLanguagesAndKindSpecificFacts(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind parser.MediaKind
		code string
		spec string
	}{
		{name: "Radarr Hindi and movie modifier", kind: parser.MediaMovie, code: "hi", spec: `{"implementation":"QualityModifierSpecification","fields":{"value":5}}`},
		{name: "Sonarr Arabic and series release type", kind: parser.MediaSeries, code: "ar", spec: `{"implementation":"ReleaseTypeSpecification","fields":{"value":4}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := testProfile(t, tc.kind)
			addFormat(t, profile, "Audio and video", 12, `[`+tc.spec+`,
				{"implementation":"LanguageSpecification","required":true,"fields":{"value":26}},
				{"implementation":"LanguageSpecification","required":true,"fields":{"value":-2}},
				{"implementation":"LanguageSpecification","required":true,"fields":{"value":1,"exceptLanguage":true}},
				{"implementation":"LanguageSpecification","fields":{"value":2}},
				{"implementation":"IndexerFlagSpecification","negate":true,"fields":{"value":1}},
				{"implementation":"ResolutionSpecification","fields":{"value":1080}},
				{"implementation":"ResolutionSpecification","fields":{"value":2160}}
			]`)
			facts := offer()
			facts.Quality.Resolution, facts.Quality.Modifier, facts.ReleaseType = 1080, 5, 4
			facts.Languages = []string{"en", tc.code}
			if s := profile.Score(facts, "en"); !s.Known || s.Value != 12 {
				t.Fatalf("score = %+v, want known 12 with required language conditions and one optional resolution", s)
			}
			mismatch := facts
			if tc.kind == parser.MediaMovie {
				mismatch.Quality.Modifier = 0
			} else {
				mismatch.ReleaseType = 0
			}
			if s := profile.Score(mismatch, "en"); !s.Known || s.Value != 0 {
				t.Fatalf("kind-specific mismatch score = %+v, want known 0", s)
			}
			facts.Languages = []string{tc.code, "fr"}
			if s := profile.Score(facts, "en"); !s.Known || s.Value != 0 {
				t.Fatalf("non-original language score = %+v, want known 0 even with optional French match", s)
			}
		})
	}
}

func TestUnknownImplementationLeavesScoreIncomplete(t *testing.T) {
	p := testProfile(t, parser.MediaMovie)
	addFormat(t, p, "Supported", 60, `[{"implementation":"SourceSpecification","fields":{"value":7}}]`)
	addFormat(t, p, "Unsupported", 50, `[{"implementation":"FutureSpecification","negate":true}]`)
	facts := offer()
	facts.Quality.Source = 7
	v := p.Evaluate(Input{Facts: facts, OriginalLanguage: "en"})
	if v.Eligible() || v.Score.Known || v.Score.Value != 60 ||
		!slices.Equal(v.Score.MatchedFormats, []MatchedFormat{{Name: "Supported", Value: 60}}) ||
		!slices.Equal(v.Reasons, []Reason{{Code: ReasonScoreUnknown}}) {
		t.Fatalf("verdict = %+v, want incomplete above-floor subtotal and rejection", v)
	}
}

func TestRegexTimeoutCannotMatchNegatedSpecification(t *testing.T) {
	p := testProfile(t, parser.MediaMovie)
	addFormat(t, p, "Bounded", 10, `[{"implementation":"ReleaseTitleSpecification","name":"Bad pattern","negate":true,"fields":{"value":"^(a|aa)+$"}}]`)
	facts := offer()
	facts.Title = strings.Repeat("a", 160) + "!"
	s := p.Score(facts, "en")
	want := []Issue{{FormatName: "Bounded", Specification: "Bad pattern", Pattern: "^(a|aa)+$"}}
	if !s.Known || s.Value != 0 || len(s.MatchedFormats) != 0 || !slices.Equal(s.Issues, want) {
		t.Fatalf("score = %+v, want known 0 and issue %+v", s, want)
	}
}
