package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const (
	reasonGuideUnavailable      tasks.IssueReason = "guide_unavailable"
	reasonUnknownTrashID        tasks.IssueReason = "unknown_trash_id"
	reasonInvalidGuideProfile   tasks.IssueReason = "invalid_guide_profile"
	reasonProfileInUse          tasks.IssueReason = "profile_in_use"
	reasonWriteFailed           tasks.IssueReason = "write_failed"
	reasonInvalidPattern        tasks.IssueReason = "invalid_pattern"
	reasonDuplicateName         tasks.IssueReason = "duplicate_custom_format_name"
	reasonRequiredExcluded      tasks.IssueReason = "required_format_excluded"
	reasonGroupNotApplicable    tasks.IssueReason = "group_not_applicable"
	reasonQualitySizeOutOfOrder tasks.IssueReason = "quality_size_out_of_order"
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
	for unknown := range missingReferences(kind, index, sel) {
		blocked = append(blocked, tasks.Issue{Subject: unknown.Subject, Reason: reasonUnknownTrashID, Message: unknown.Error()})
	}
	for _, selected := range sel.QualityProfiles {
		if profile, ok := guide.Profiles[selected.TrashID]; ok {
			if err := validateProfile(kind, profile); err != nil {
				blocked = append(blocked, tasks.Issue{Subject: selected.TrashID, Reason: reasonInvalidGuideProfile, Message: err.Error()})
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
			notApplicable = append(notApplicable, tasks.Issue{Subject: group.TrashID, Reason: reasonGroupNotApplicable, Message: "added group includes none of the selected profiles"})
		}
	}

	// Collect the requested set before validating individual formats so name collisions skip all
	// participants, even across profiles.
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
					requiredExcluded = append(requiredExcluded, tasks.Issue{Subject: member.ID, Reason: reasonRequiredExcluded, Message: "required format cannot be excluded"})
				}
				if member.Required || !excluded && (member.Default || options.SelectAll || slices.Contains(options.Select, member.ID)) {
					score(member.ID)
				}
			}
		}
		plan.profiles[selected.TrashID] = plannedProfile{profile, selected, scores}
	}

	inUse := make(map[string]int)
	for _, format := range wanted {
		inUse[strings.ToUpper(format.Name)]++
	}
	var duplicates []tasks.Issue
	reported := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(wanted)) {
		format := wanted[id]
		invalid := checkPatterns(format.Specifications)
		if invalid != nil {
			plan.skipped = append(plan.skipped, tasks.Issue{Subject: id, Reason: reasonInvalidPattern, Message: invalid.Error()})
		}
		name := strings.ToUpper(format.Name)
		if inUse[name] > 1 {
			if !reported[name] {
				duplicates = append(duplicates, tasks.Issue{Subject: format.Name, Reason: reasonDuplicateName, Message: "multiple synced formats have this name"})
				reported[name] = true
			}
		} else if invalid == nil {
			plan.formats[id] = format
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
				plan.skipped = append(plan.skipped, tasks.Issue{Subject: q.Name, Reason: reasonQualitySizeOutOfOrder, Message: "min, preferred and max sizes are out of order"})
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

func validateProfile(kind parser.MediaKind, profile trash.Profile) error {
	qualities := parser.Qualities(kind)
	items, used := make(map[string]bool), make(map[string]bool)
	cutoffAllowed := false
	for _, item := range profile.Items {
		if items[item.Name] {
			return fmt.Errorf("item %q is listed twice", item.Name)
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
				return fmt.Errorf("unknown quality %q", name)
			}
			if used[name] {
				return fmt.Errorf("quality %q is listed twice", name)
			}
			used[name] = true
		}
	}
	if !cutoffAllowed {
		return fmt.Errorf("cutoff %q is not an allowed item", profile.Cutoff)
	}
	return nil
}

func checkPatterns(raw json.RawMessage) error {
	var specs []struct {
		Implementation string          `json:"implementation"`
		Fields         json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(raw, &specs); err != nil {
		return err
	}
	for _, spec := range specs {
		switch spec.Implementation {
		case "ReleaseTitleSpecification", "ReleaseGroupSpecification":
			var fields struct {
				Value *string `json:"value"`
			}
			if err := json.Unmarshal(spec.Fields, &fields); err != nil {
				return fmt.Errorf("%s pattern: %w", spec.Implementation, err)
			}
			if fields.Value == nil {
				return errors.New(spec.Implementation + " has no pattern")
			}
			if _, err := parser.Compile(*fields.Value, regexp2.IgnoreCase); err != nil {
				return fmt.Errorf("%s pattern: %w", spec.Implementation, err)
			}
		}
	}
	return nil
}
