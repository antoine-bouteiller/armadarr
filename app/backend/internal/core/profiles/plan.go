package profiles

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const (
	reasonGuideUnavailable            tasks.IssueReason = "guide_unavailable"
	reasonUnknownTrashID              tasks.IssueReason = "unknown_trash_id"
	reasonTrashReferenceMismatch      tasks.IssueReason = "trash_reference_mismatch"
	reasonInvalidGuideProfile         tasks.IssueReason = "invalid_guide_profile"
	reasonProfileInUse                tasks.IssueReason = "profile_in_use"
	reasonWriteFailed                 tasks.IssueReason = "write_failed"
	reasonInvalidPattern              tasks.IssueReason = "invalid_pattern"
	reasonMissingPattern              tasks.IssueReason = "missing_pattern"
	reasonInvalidFormatSpecifications tasks.IssueReason = "invalid_format_specifications"
	reasonDuplicateName               tasks.IssueReason = "duplicate_custom_format_name"
	reasonRequiredExcluded            tasks.IssueReason = "required_format_excluded"
	reasonGroupNotApplicable          tasks.IssueReason = "group_not_applicable"
	reasonQualitySizeOutOfOrder       tasks.IssueReason = "quality_size_out_of_order"
)

type plannedProfile struct {
	guide    trash.Profile
	selected SelectedProfile
	scores   map[string]int
}

type kindPlan struct {
	profiles map[string]plannedProfile
	formats  map[string]trash.Format
	sizes    map[string]qualitySize
	skipped  []tasks.Issue
}

// planKind applies the saved selection to this download, allowing the guide changes that can
// produce a partial result. No writes are attempted until the whole kind has been planned.
func planKind(kind parser.MediaKind, guide trash.Kind, index KindIndex, sel KindSelection) (kindPlan, []tasks.Issue) {
	var blocked []tasks.Issue
	for unknown, reference := range missingReferences(kind, index, sel) {
		params := map[string]string{"kind": string(kind)}
		reason := reasonUnknownTrashID
		if reference != "" {
			reason = reasonTrashReferenceMismatch
			params["reference"] = reference
		}
		blocked = append(blocked, tasks.Issue{Subject: unknown.Subject, Reason: reason, Params: params})
	}
	for _, selected := range sel.QualityProfiles {
		if profile, ok := guide.Profiles[selected.TrashID]; ok {
			if err := validateProfile(kind, profile); err != nil {
				blocked = append(blocked, tasks.Issue{Subject: selected.TrashID, Reason: reasonInvalidGuideProfile, Params: map[string]string{"name": err.name}})
			}
		}
	}
	if len(blocked) > 0 {
		return kindPlan{}, uniqueIssues(blocked)
	}
	plan := kindPlan{profiles: make(map[string]plannedProfile), formats: make(map[string]trash.Format), sizes: make(map[string]qualitySize)}
	requiredExcluded, notApplicable := []tasks.Issue(nil), []tasks.Issue(nil)
	add := make(map[string]AddedGroup, len(sel.CustomFormatGroups.Add))
	for _, group := range sel.CustomFormatGroups.Add {
		add[group.TrashID] = group
		if !groupApplies(guide.Groups[group.TrashID], sel.QualityProfiles) {
			notApplicable = append(notApplicable, tasks.Issue{Subject: group.TrashID, Reason: reasonGroupNotApplicable})
		}
	}

	wanted := make(map[string]trash.Format)
	for _, selected := range sel.QualityProfiles {
		profile := guide.Profiles[selected.TrashID]
		scores := make(map[string]int)
		score := func(id string) {
			if format, ok := guide.Formats[id]; ok {
				wanted[id] = format
				value, found := format.Scores[profile.ScoreSet]
				if !found || profile.ScoreSet == "" {
					value = format.Scores["default"]
				}
				scores[id] = value
			}
		}
		for _, id := range profile.FormatItems {
			score(id)
		}
		for id, group := range guide.Groups {
			if !slices.Contains(group.Profiles, selected.TrashID) {
				continue
			}
			options, added := add[id]
			if !added && (!group.Default || slices.Contains(sel.CustomFormatGroups.Skip, id)) {
				continue
			}
			for _, member := range group.Formats {
				excluded := slices.Contains(options.Exclude, member.ID)
				if member.Required && excluded {
					requiredExcluded = append(requiredExcluded, tasks.Issue{Subject: member.ID, Reason: reasonRequiredExcluded})
				}
				if member.Required || !excluded && (member.Default || options.SelectAll || slices.Contains(options.Select, member.ID)) {
					score(member.ID)
				}
			}
		}
		plan.profiles[selected.TrashID] = plannedProfile{profile, selected, scores}
	}

	nameCounts := make(map[string]int)
	for _, id := range slices.Sorted(maps.Keys(wanted)) {
		format := wanted[id]
		if issue := checkPatterns(id, format.Specifications); issue != nil {
			plan.skipped = append(plan.skipped, *issue)
			continue
		}
		plan.formats[id] = format
		nameCounts[strings.ToUpper(format.Name)]++
	}
	var duplicates []tasks.Issue
	reported := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(plan.formats)) {
		format := plan.formats[id]
		name := strings.ToUpper(format.Name)
		if nameCounts[name] > 1 {
			delete(plan.formats, id)
			if !reported[name] {
				duplicates = append(duplicates, tasks.Issue{Subject: format.Name, Reason: reasonDuplicateName})
				reported[name] = true
			}
		}
	}
	for _, p := range plan.profiles {
		for id := range p.scores {
			if _, ok := plan.formats[id]; !ok {
				delete(p.scores, id)
			}
		}
	}
	// Add issues in reason precedence order; the reporter accepts only one per subject.
	plan.skipped = append(plan.skipped, duplicates...)
	plan.skipped = append(plan.skipped, requiredExcluded...)
	plan.skipped = append(plan.skipped, notApplicable...)
	if def := sel.QualityDefinition; def != nil {
		for _, q := range guide.Presets[def.Type].Qualities {
			if size, ok := resolveSize(kind, q, overrideFor(def, q.Name), def.PreferredRatio); ok {
				plan.sizes[q.Name] = size
			} else {
				plan.skipped = append(plan.skipped, tasks.Issue{Subject: q.Name, Reason: reasonQualitySizeOutOfOrder})
			}
		}
	}
	plan.skipped = uniqueIssues(plan.skipped)
	return plan, nil
}

func uniqueIssues(issues []tasks.Issue) []tasks.Issue {
	seen := make(map[string]bool, len(issues))
	return slices.DeleteFunc(issues, func(issue tasks.Issue) bool {
		duplicate := seen[issue.Subject]
		seen[issue.Subject] = true
		return duplicate
	})
}

type invalidProfileItem struct{ name string }

func validateProfile(kind parser.MediaKind, profile trash.Profile) *invalidProfileItem {
	qualities := parser.Qualities(kind)
	items, used := make(map[string]bool), make(map[string]bool)
	cutoffAllowed := false
	for _, item := range profile.Items {
		if items[item.Name] {
			return &invalidProfileItem{item.Name}
		}
		items[item.Name] = true
		if item.Name == profile.Cutoff && item.Allowed {
			cutoffAllowed = true
		}
		names := item.Items
		if len(names) == 0 {
			names = []string{item.Name}
		}
		for _, name := range names {
			if !slices.Contains(qualities, name) {
				return &invalidProfileItem{name}
			}
			if used[name] {
				return &invalidProfileItem{name}
			}
			used[name] = true
		}
	}
	if !cutoffAllowed {
		return &invalidProfileItem{profile.Cutoff}
	}
	return nil
}

func checkPatterns(id string, raw json.RawMessage) *tasks.Issue {
	var specs []struct {
		Implementation string          `json:"implementation"`
		Fields         json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(raw, &specs); err != nil {
		return &tasks.Issue{Subject: id, Reason: reasonInvalidFormatSpecifications, Params: map[string]string{"error": err.Error()}}
	}
	for _, spec := range specs {
		switch spec.Implementation {
		case "ReleaseTitleSpecification", "ReleaseGroupSpecification":
			var fields struct {
				Value *string `json:"value"`
			}
			if err := json.Unmarshal(spec.Fields, &fields); err != nil {
				return &tasks.Issue{Subject: id, Reason: reasonInvalidPattern, Params: map[string]string{"specification": spec.Implementation, "error": err.Error()}}
			}
			if fields.Value == nil {
				return &tasks.Issue{Subject: id, Reason: reasonMissingPattern, Params: map[string]string{"specification": spec.Implementation}}
			}
			if _, err := parser.Compile(*fields.Value, regexp2.IgnoreCase); err != nil {
				return &tasks.Issue{Subject: id, Reason: reasonInvalidPattern, Params: map[string]string{"specification": spec.Implementation, "error": err.Error()}}
			}
		}
	}
	return nil
}
