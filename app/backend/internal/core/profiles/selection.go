package profiles

import (
	"bytes"
	"encoding/json"
	"fmt"
	"iter"
	"math"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

// Selection is the profiles.trash_sync setting. Its zero value uses defaults for naming only.
type Selection struct {
	Movie  KindSelection `json:"movie"`
	Series KindSelection `json:"series"`
}

// KindSelection selects profiles, groups and optional size limits for one media kind.
type KindSelection struct {
	QualityProfiles    []SelectedProfile   `json:"quality_profiles"`
	CustomFormatGroups SelectedGroups      `json:"custom_format_groups"`
	QualityDefinition  *SelectedDefinition `json:"quality_definition,omitempty"`
	MediaNaming        SelectedMediaNaming `json:"media_naming,omitzero"`
}

// SelectedProfile selects a whole guide profile with optional overrides.
type SelectedProfile struct {
	TrashID               string `json:"trash_id"`
	MinFormatScore        *int32 `json:"min_format_score,omitempty"`
	CutoffFormatScore     *int32 `json:"cutoff_format_score,omitempty"`
	MinUpgradeFormatScore *int32 `json:"min_upgrade_format_score,omitempty"`
	UpgradeAllowed        *bool  `json:"upgrade_allowed,omitempty"`
}

// SelectedGroups configures exceptions to the guide's default group selection.
type SelectedGroups struct {
	Skip []string     `json:"skip"`
	Add  []AddedGroup `json:"add"`
}

// AddedGroup enables a group and customizes the formats it adds.
type AddedGroup struct {
	TrashID   string   `json:"trash_id"`
	Select    []string `json:"select"`
	Exclude   []string `json:"exclude"`
	SelectAll bool     `json:"select_all"`
}

// SelectedDefinition selects a size preset with optional overrides and ratio.
type SelectedDefinition struct {
	Type           string         `json:"type"`
	PreferredRatio *float64       `json:"preferred_ratio,omitempty"`
	Qualities      []SizeOverride `json:"qualities,omitempty"`
}

// SizeOverride replaces the named sizes of a quality in the preset.
type SizeOverride struct {
	Name      string   `json:"name"`
	Min       *float64 `json:"min,omitempty"`
	Preferred *Limit   `json:"preferred,omitempty"`
	Max       *Limit   `json:"max,omitempty"`
}

// Limit is a JSON number or the string "unlimited". A nil *Limit means no override.
type Limit struct {
	Value     float64
	Unlimited bool
}

// MarshalJSON emits the numeric size or the unlimited marker.
func (l Limit) MarshalJSON() ([]byte, error) {
	if l.Unlimited {
		return []byte(`"unlimited"`), nil
	}
	return json.Marshal(l.Value)
}

// UnmarshalJSON reads a numeric size or the unlimited marker.
func (l *Limit) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte(`"unlimited"`)) {
		*l = Limit{Unlimited: true}
		return nil
	}
	var value *float64
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return fmt.Errorf("invalid size limit %s: expected a number or unlimited", raw)
	}
	*l = Limit{Value: *value}
	return nil
}

// InvalidSelection names the first rule a requested selection breaks against the guide.
type InvalidSelection struct {
	MediaKind parser.MediaKind
	Subject   string
	Rule      string
}

func (e *InvalidSelection) Error() string {
	return fmt.Sprintf("%s selection %q: %s", e.MediaKind, e.Subject, e.Rule)
}

var mediaKinds = [...]parser.MediaKind{parser.MediaMovie, parser.MediaSeries}

func validateSelection(index GuideIndex, sel Selection) error {
	type rule func(parser.MediaKind, KindIndex, KindSelection) *InvalidSelection
	for _, check := range []rule{unknownReferences, validateNaming, duplicateEntries, conflictingGroupOptions, excludesRequired, invalidSizes, nonApplicableGroups} {
		for _, part := range []struct {
			kind  parser.MediaKind
			index KindIndex
			sel   KindSelection
		}{{parser.MediaMovie, index.Movie, sel.Movie}, {parser.MediaSeries, index.Series, sel.Series}} {
			if invalid := check(part.kind, part.index, part.sel); invalid != nil {
				return invalid
			}
		}
	}
	return nil
}

func unknownReferences(kind parser.MediaKind, index KindIndex, sel KindSelection) *InvalidSelection {
	for problem := range missingReferences(kind, index, sel) {
		return problem
	}
	return nil
}

// missingReferences enumerates independent failures in selection order. Settings validation
// stops at the first; sync reports all blocked subjects.
func missingReferences(kind parser.MediaKind, index KindIndex, sel KindSelection) iter.Seq2[*InvalidSelection, string] {
	return func(yield func(*InvalidSelection, string) bool) {
		for _, profile := range sel.QualityProfiles {
			if _, ok := index.Profiles[profile.TrashID]; !ok {
				if !yield(&InvalidSelection{kind, profile.TrashID, "unknown profile trash ID"}, "") {
					return
				}
			}
		}
		for _, id := range sel.CustomFormatGroups.Skip {
			if _, ok := index.Groups[id]; !ok {
				if !yield(&InvalidSelection{kind, id, "unknown skipped group trash ID"}, "") {
					return
				}
			}
		}
		for _, added := range sel.CustomFormatGroups.Add {
			group, ok := index.Groups[added.TrashID]
			if !ok {
				if !yield(&InvalidSelection{kind, added.TrashID, "unknown added group trash ID"}, "") {
					return
				}
				continue
			}
			for _, ids := range [][]string{added.Select, added.Exclude} {
				for _, id := range ids {
					if !slices.ContainsFunc(group.Formats, func(f trash.GroupFormat) bool { return f.ID == id }) {
						if !yield(&InvalidSelection{kind, id, fmt.Sprintf("group %q does not contain the format", added.TrashID)}, added.TrashID) {
							return
						}
						continue
					}
					if _, ok := index.Formats[id]; !ok {
						if !yield(&InvalidSelection{kind, id, "unknown format trash ID"}, "") {
							return
						}
					}
				}
			}
		}
		if def := sel.QualityDefinition; def != nil {
			preset, ok := index.Presets[def.Type]
			if !ok {
				yield(&InvalidSelection{kind, def.Type, "unknown quality preset type"}, "")
				return
			}
			for _, override := range def.Qualities {
				if !slices.ContainsFunc(preset.Qualities, func(q trash.Quality) bool { return q.Name == override.Name }) {
					if !yield(&InvalidSelection{kind, override.Name, fmt.Sprintf("quality not in preset %q", def.Type)}, def.Type) {
						return
					}
				}
			}
		}
	}
}

func duplicateEntries(kind parser.MediaKind, _ KindIndex, sel KindSelection) *InvalidSelection {
	profiles := make(map[string]bool)
	for _, p := range sel.QualityProfiles {
		if profiles[p.TrashID] {
			return &InvalidSelection{kind, p.TrashID, "profile is listed twice"}
		}
		profiles[p.TrashID] = true
	}
	groups := make(map[string]bool)
	for _, group := range sel.CustomFormatGroups.Add {
		if groups[group.TrashID] {
			return &InvalidSelection{kind, group.TrashID, "group is listed twice in add"}
		}
		if slices.Contains(sel.CustomFormatGroups.Skip, group.TrashID) {
			return &InvalidSelection{kind, group.TrashID, "group is in both add and skip"}
		}
		groups[group.TrashID] = true
	}
	return nil
}

func conflictingGroupOptions(kind parser.MediaKind, _ KindIndex, sel KindSelection) *InvalidSelection {
	for _, group := range sel.CustomFormatGroups.Add {
		if group.SelectAll && len(group.Select) > 0 {
			return &InvalidSelection{kind, group.TrashID, "group has both select and select_all"}
		}
		for _, id := range group.Select {
			if slices.Contains(group.Exclude, id) {
				return &InvalidSelection{kind, id, "format is in both select and exclude"}
			}
		}
	}
	return nil
}

func excludesRequired(kind parser.MediaKind, index KindIndex, sel KindSelection) *InvalidSelection {
	for _, added := range sel.CustomFormatGroups.Add {
		for _, format := range index.Groups[added.TrashID].Formats {
			if format.Required && slices.Contains(added.Exclude, format.ID) {
				return &InvalidSelection{kind, format.ID, "excluded format is required"}
			}
		}
	}
	return nil
}

func invalidSizes(kind parser.MediaKind, index KindIndex, sel KindSelection) *InvalidSelection {
	if def := sel.QualityDefinition; def != nil {
		if r := def.PreferredRatio; r != nil && !(*r >= 0 && *r <= 1) {
			return &InvalidSelection{kind, def.Type, "preferred_ratio must be between 0 and 1"}
		}
		for _, q := range index.Presets[def.Type].Qualities {
			if _, ok := resolveSize(kind, q, overrideFor(def, q.Name), def.PreferredRatio); !ok {
				return &InvalidSelection{kind, q.Name, "min, preferred and max sizes are out of order"}
			}
		}
	}
	return nil
}

func nonApplicableGroups(kind parser.MediaKind, index KindIndex, sel KindSelection) *InvalidSelection {
	for _, added := range sel.CustomFormatGroups.Add {
		if !groupApplies(index.Groups[added.TrashID], sel.QualityProfiles) {
			return &InvalidSelection{kind, added.TrashID, "added group includes none of the selected profiles"}
		}
	}
	return nil
}

func groupApplies(group trash.Group, profiles []SelectedProfile) bool {
	return slices.ContainsFunc(profiles, func(p SelectedProfile) bool { return slices.Contains(group.Profiles, p.TrashID) })
}

func overrideFor(def *SelectedDefinition, name string) SizeOverride {
	if i := slices.IndexFunc(def.Qualities, func(q SizeOverride) bool { return q.Name == name }); i >= 0 {
		return def.Qualities[i]
	}
	return SizeOverride{}
}

type qualitySize struct {
	Min       float64
	Preferred *float64
	Max       *float64
}

func resolveSize(kind parser.MediaKind, quality trash.Quality, override SizeOverride, ratio *float64) (qualitySize, bool) {
	preferredLimit, maxLimit := 1999.0, 2000.0
	if kind == parser.MediaSeries {
		preferredLimit, maxLimit = 995, 1000
	}
	minSize := valueOr(override.Min, quality.Min)
	maxValue := valueOr(override.Max, Limit{Value: quality.Max})
	preferred := valueOr(override.Preferred, Limit{Value: quality.Preferred})
	if !finite(minSize) || !maxValue.Unlimited && !finite(maxValue.Value) || !preferred.Unlimited && !finite(preferred.Value) {
		return qualitySize{}, false
	}
	maximum := orderedLimit(maxValue)
	if ratio != nil {
		ceiling := min(maximum, preferredLimit)
		preferred = Limit{Value: math.RoundToEven((minSize+(ceiling-minSize)*(*ratio))*10) / 10}
	}
	preference := orderedLimit(preferred)
	if !(minSize <= preference && preference <= maximum) {
		return qualitySize{}, false
	}
	return qualitySize{minSize, limitValue(preferred, preferredLimit), limitValue(maxValue, maxLimit)}, true
}

func orderedLimit(limit Limit) float64 {
	if limit.Unlimited {
		return math.Inf(1)
	}
	return limit.Value
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func limitValue(limit Limit, ceiling float64) *float64 {
	if limit.Unlimited || limit.Value >= ceiling {
		return nil
	}
	return &limit.Value
}

func valueOr[T any](value *T, fallback T) T {
	if value != nil {
		return *value
	}
	return fallback
}
