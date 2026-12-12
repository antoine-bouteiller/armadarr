package profiles

import (
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

func TestPlanGroupSelectAllKeepsRequiredAndHonorsExclusion(t *testing.T) {
	guide := trash.Kind{
		Profiles: map[string]trash.Profile{
			"p": {Name: "Movie", ScoreSet: "movie-set", Cutoff: "WEBDL-1080p", Items: []trash.Item{{Name: "WEBDL-1080p", Allowed: true}}},
		},
		Groups: map[string]trash.Group{
			"g": {Profiles: []string{"p"}, Formats: []trash.GroupFormat{{ID: "required", Required: true}, {ID: "default", Default: true}, {ID: "optional"}}},
		},
		Formats: map[string]trash.Format{
			"required": {Name: "Required", Specifications: []byte(`[]`), Scores: map[string]int{"movie-set": 0, "default": 200}},
			"default":  {Name: "Default", Specifications: []byte(`[]`)},
			"optional": {Name: "Optional", Specifications: []byte(`[]`), Scores: map[string]int{"default": -5}},
		},
	}
	sel := KindSelection{
		QualityProfiles:    []SelectedProfile{{TrashID: "p"}},
		CustomFormatGroups: SelectedGroups{Add: []AddedGroup{{TrashID: "g", SelectAll: true, Exclude: []string{"default", "required"}}}},
	}
	plan, stopped := planKind(parser.MediaMovie, guide, indexKind(guide), sel)
	if stopped != nil {
		t.Fatal(stopped)
	}
	if want := map[string]int{"required": 0, "optional": -5}; !reflect.DeepEqual(plan.profiles["p"].scores, want) {
		t.Fatalf("scores = %v; want %v", plan.profiles["p"].scores, want)
	}
	if len(plan.skipped) != 1 || plan.skipped[0].Subject != "required" || plan.skipped[0].Reason != "required_format_excluded" {
		t.Fatalf("skipped = %+v; want only the ineffective required exclusion", plan.skipped)
	}
}

func TestGuideProfileRequiresDistinctLeavesAndAnAllowedTopLevelCutoff(t *testing.T) {
	items := []trash.Item{
		{Name: "Web", Allowed: true, Items: []string{"WEBDL-1080p", "WEBRip-1080p"}},
		{Name: "DVD", Allowed: false},
	}
	base := trash.Profile{Cutoff: "Web", Items: items}
	if err := validateProfile(parser.MediaMovie, base); err != nil {
		t.Fatalf("valid group cutoff: %v", err)
	}
	for _, tc := range []struct {
		name    string
		profile trash.Profile
	}{
		{"duplicate leaf across groups", trash.Profile{Cutoff: "Web", Items: append(items, trash.Item{Name: "Web2", Items: []string{"WEBDL-1080p"}})}},
		{"disallowed cutoff", trash.Profile{Cutoff: "DVD", Items: items}},
		{"cutoff names a member, not an item", trash.Profile{Cutoff: "WEBDL-1080p", Items: items}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateProfile(parser.MediaMovie, tc.profile); err == nil {
				t.Fatalf("accepted %s", tc.name)
			}
		})
	}
}

func TestPlanReportsAllBlockedSubjectsAndPrefersUnknownReferenceForSameSubject(t *testing.T) {
	guide := trash.Kind{
		Profiles: map[string]trash.Profile{"malformed": {}},
		Groups:   map[string]trash.Group{"group": {}},
	}
	sel := KindSelection{
		QualityProfiles:    []SelectedProfile{{TrashID: "missing"}, {TrashID: "malformed"}},
		CustomFormatGroups: SelectedGroups{Add: []AddedGroup{{TrashID: "group", Select: []string{"malformed"}}}},
		QualityDefinition:  &SelectedDefinition{Type: "size-preset"},
	}
	_, issues := planKind(parser.MediaMovie, guide, indexKind(guide), sel)
	got := make(map[string]string)
	for _, issue := range issues {
		if _, duplicate := got[issue.Subject]; duplicate {
			t.Fatalf("duplicate issue for %q", issue.Subject)
		}
		got[issue.Subject] = string(issue.Reason)
	}
	want := map[string]string{"missing": "unknown_trash_id", "malformed": "trash_reference_mismatch", "size-preset": "unknown_trash_id"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blocked subjects = %v; want %v", got, want)
	}
}

func TestFormatsWithNamesDifferingOnlyInCaseAreBothSkipped(t *testing.T) {
	guide := trash.Kind{
		Profiles: map[string]trash.Profile{
			"movie": {Name: "Movie", Cutoff: "DVD", Items: []trash.Item{{Name: "DVD", Allowed: true}}, FormatItems: map[string]string{"first": "a", "second": "b"}},
		},
		Formats: map[string]trash.Format{
			"a": {Name: "WEB Tier", Specifications: []byte(`[]`)},
			"b": {Name: "Web Tier", Specifications: []byte(`[]`)},
		},
	}
	selection := KindSelection{QualityProfiles: []SelectedProfile{{TrashID: "movie"}}}
	plan, blocked := planKind(parser.MediaMovie, guide, indexKind(guide), selection)
	if len(blocked) != 0 || len(plan.formats) != 0 || len(plan.profiles["movie"].scores) != 0 ||
		len(plan.skipped) != 1 || plan.skipped[0].Subject != "WEB Tier" || plan.skipped[0].Reason != "duplicate_custom_format_name" {
		t.Fatalf("case-only duplicate names should be skipped with one issue: plan=%+v, blocked=%+v", plan, blocked)
	}
}

func TestInvalidFormatDoesNotSuppressAValidFormatWithTheSameName(t *testing.T) {
	guide := trash.Kind{
		Profiles: map[string]trash.Profile{
			"movie": {Cutoff: "DVD", Items: []trash.Item{{Name: "DVD", Allowed: true}}, FormatItems: map[string]string{"first": "valid", "second": "invalid"}},
		},
		Formats: map[string]trash.Format{
			"valid":   {Name: "WEB", Specifications: []byte(`[]`), Scores: map[string]int{"default": 50}},
			"invalid": {Name: "WEB", Specifications: []byte(`[{"implementation":"ReleaseTitleSpecification","fields":{"value":"(?<=x"}}]`)},
		},
	}
	selection := KindSelection{QualityProfiles: []SelectedProfile{{TrashID: "movie"}}}
	plan, blocked := planKind(parser.MediaMovie, guide, indexKind(guide), selection)
	if len(blocked) != 0 || !reflect.DeepEqual(plan.profiles["movie"].scores, map[string]int{"valid": 50}) ||
		len(plan.skipped) != 1 || plan.skipped[0].Subject != "invalid" || plan.skipped[0].Reason != "invalid_pattern" {
		t.Fatalf("invalid format should not affect the valid format's score: plan=%+v, blocked=%+v", plan, blocked)
	}
}
