// Package evaluation scores and selects releases against synced quality profiles.
package evaluation

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/dlclark/regexp2/v2"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

// Facts are parser-derived facts for a release or file. Languages are normalized base codes.
// For an existing file, Quality.Name and Version come from storage rather than the parser.
type Facts struct {
	Parsed              bool
	Title, ReleaseGroup string
	Quality             parser.Quality
	Languages           []string
	ReleaseType         int   // Sonarr's release type, unused for movies
	SizeBytes           int64 // nonpositive means unknown
}

// Score reports a total and the named formats that contributed to it. If Known is false, Value
// and MatchedFormats are only the contributions of supported formats and must not drive selection.
type Score struct {
	Value          int64
	Known          bool
	MatchedFormats []MatchedFormat
	Issues         []Issue // Evaluate also includes issues from distinct existing files
}

// MatchedFormat is one scored format that matched the release.
type MatchedFormat struct {
	Name            string
	Value           int32
	IncludeInRename bool
}

// Issue identifies a bounded regex match that failed. FileID is zero for the offered release.
type Issue struct {
	FormatName, Specification, Pattern string
	FileID                             int32
}

const (
	sourceSpec      = "SourceSpecification"
	resolutionSpec  = "ResolutionSpecification"
	titleSpec       = "ReleaseTitleSpecification"
	groupSpec       = "ReleaseGroupSpecification"
	flagsSpec       = "IndexerFlagSpecification"
	modifierSpec    = "QualityModifierSpecification"
	releaseTypeSpec = "ReleaseTypeSpecification"
	languageSpec    = "LanguageSpecification"
)

type format struct {
	name            string
	value           int32
	groups          [][]condition
	supported       bool
	includeInRename bool
}

type condition struct {
	implementation   string
	name             string
	negate, required bool
	number           int
	language         string
	exceptLanguage   bool
	pattern          *regexp2.Regexp
}

func decodeFormat(kind parser.MediaKind, name string, value int32, raw string) (format, error) {
	var specs []struct {
		Implementation string
		Name           string
		Negate         bool
		Required       bool
		Fields         struct {
			Value          json.RawMessage
			ExceptLanguage bool
		}
	}
	compiled := format{name: name, value: value, supported: true}
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		return format{}, err
	}
	groupIndex := make(map[string]int)
	for _, spec := range specs {
		cond := condition{implementation: spec.Implementation, name: spec.Name, negate: spec.Negate, required: spec.Required}
		var err error
		switch spec.Implementation {
		case titleSpec, groupSpec:
			var pattern string
			if err = json.Unmarshal(spec.Fields.Value, &pattern); err == nil {
				cond.pattern, err = parser.Compile(pattern, regexp2.IgnoreCase)
			}
		case languageSpec:
			err = json.Unmarshal(spec.Fields.Value, &cond.number)
			cond.language = parser.LanguageCode(kind, cond.number)
			cond.exceptLanguage = spec.Fields.ExceptLanguage
		case sourceSpec, resolutionSpec, flagsSpec, modifierSpec, releaseTypeSpec:
			if spec.Implementation == modifierSpec && kind != parser.MediaMovie || spec.Implementation == releaseTypeSpec && kind != parser.MediaSeries {
				compiled.supported = false
				continue
			}
			err = json.Unmarshal(spec.Fields.Value, &cond.number)
		default:
			compiled.supported = false
			continue
		}
		if err != nil {
			return format{}, fmt.Errorf("%s: %w", spec.Implementation, err)
		}
		i, exists := groupIndex[spec.Implementation]
		if !exists {
			i = len(compiled.groups)
			groupIndex[spec.Implementation] = i
			compiled.groups = append(compiled.groups, nil)
		}
		compiled.groups[i] = append(compiled.groups[i], cond)
	}
	return compiled, nil
}

// Score evaluates the custom formats independently of title matching and coverage.
func (p *Profile) Score(facts Facts, originalLanguage string) Score {
	if !facts.Parsed {
		return Score{}
	}
	score := Score{Known: true}
	for _, compiled := range p.formats {
		if !compiled.supported {
			score.Known = false
			continue
		}
		allGroups := true
		for _, group := range compiled.groups {
			required, anyMatch := true, false
			for _, cond := range group {
				matched, err := cond.matches(facts, originalLanguage)
				if err != nil {
					name := cond.name
					if name == "" {
						name = cond.implementation
					}
					score.Issues = append(score.Issues, Issue{FormatName: compiled.name, Specification: name, Pattern: cond.pattern.String()})
				}
				ok := err == nil && matched != cond.negate
				required = required && (!cond.required || ok)
				anyMatch = anyMatch || ok
			}
			allGroups = allGroups && required && anyMatch
		}
		if allGroups {
			score.Value += int64(compiled.value)
			score.MatchedFormats = append(score.MatchedFormats, MatchedFormat{Name: compiled.name, Value: compiled.value, IncludeInRename: compiled.includeInRename})
		}
	}
	return score
}

func (cond condition) matches(facts Facts, originalLanguage string) (bool, error) {
	switch cond.implementation {
	case titleSpec:
		return cond.pattern.MatchString(facts.Title)
	case groupSpec:
		return cond.pattern.MatchString(facts.ReleaseGroup)
	case sourceSpec:
		return facts.Quality.Source == cond.number, nil
	case resolutionSpec:
		return facts.Quality.Resolution == cond.number, nil
	case modifierSpec:
		return facts.Quality.Modifier == cond.number, nil
	case releaseTypeSpec:
		return facts.ReleaseType == cond.number, nil
	case languageSpec:
		language := cond.language
		if cond.number == parser.LanguageOriginal {
			language = originalLanguage
		}
		if cond.exceptLanguage {
			return slices.ContainsFunc(facts.Languages, func(l string) bool { return l != language }), nil
		}
		return language != "" && slices.Contains(facts.Languages, language), nil
	default: // Indexer flags are absent on indexer offers and files.
		return false, nil
	}
}
