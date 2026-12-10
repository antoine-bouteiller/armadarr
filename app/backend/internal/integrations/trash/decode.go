package trash

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// A file is rejected when it lacks the fields the sync cannot do without, so a guide that moved
// them fails the download instead of syncing an empty guide.

func decodeProfile(data []byte) (Profile, error) {
	var raw struct {
		ID                    string            `json:"trash_id"`
		Name                  string            `json:"name"`
		Description           string            `json:"trash_description"`
		ScoreSet              string            `json:"trash_score_set"`
		UpgradeAllowed        bool              `json:"upgradeAllowed"`
		Cutoff                string            `json:"cutoff"`
		MinFormatScore        int               `json:"minFormatScore"`
		CutoffFormatScore     int               `json:"cutoffFormatScore"`
		MinUpgradeFormatScore int               `json:"minUpgradeFormatScore"`
		Language              string            `json:"language"`
		Items                 []Item            `json:"items"`
		FormatItems           map[string]string `json:"formatItems"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Profile{}, err
	}
	if err := require(raw.ID != "", "trash_id"); err != nil {
		return Profile{}, err
	}
	if err := require(raw.Name != "", "name"); err != nil {
		return Profile{}, err
	}
	return Profile(raw), nil
}

func decodeFormat(data []byte) (Format, error) {
	var raw struct {
		ID              string          `json:"trash_id"`
		Name            string          `json:"name"`
		Description     string          `json:"trash_description"`
		Scores          map[string]int  `json:"trash_scores"`
		Specifications  json.RawMessage `json:"specifications"`
		IncludeInRename bool            `json:"includeCustomFormatWhenRenaming"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Format{}, err
	}
	if err := require(raw.ID != "", "trash_id"); err != nil {
		return Format{}, err
	}
	if err := require(raw.Name != "", "name"); err != nil {
		return Format{}, err
	}
	if err := require(len(raw.Specifications) > 0 && !bytes.Equal(raw.Specifications, []byte("null")), "specifications"); err != nil {
		return Format{}, err
	}
	return Format(raw), nil
}

func decodeGroup(data []byte) (Group, error) {
	var raw struct {
		ID          string `json:"trash_id"`
		Name        string `json:"name"`
		Description string `json:"trash_description"`
		Default     string `json:"default"`
		Formats     []struct {
			ID       string `json:"trash_id"`
			Name     string `json:"name"`
			Required bool   `json:"required"`
			Default  bool   `json:"default"`
		} `json:"custom_formats"`
		QualityProfiles struct {
			Include map[string]string `json:"include"`
		} `json:"quality_profiles"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Group{}, err
	}
	if err := require(raw.ID != "", "trash_id"); err != nil {
		return Group{}, err
	}
	if err := require(raw.Name != "", "name"); err != nil {
		return Group{}, err
	}
	group := Group{
		ID:          raw.ID,
		Name:        raw.Name,
		Description: raw.Description,
		Default:     raw.Default == "true",
	}
	for _, format := range raw.Formats {
		if err := require(format.ID != "", "custom_formats trash_id"); err != nil {
			return Group{}, err
		}
		group.Formats = append(group.Formats, GroupFormat(format))
	}
	for _, id := range raw.QualityProfiles.Include {
		group.Profiles = append(group.Profiles, id)
	}
	sort.Strings(group.Profiles)
	return group, nil
}

func decodePreset(data []byte) (Preset, error) {
	var raw struct {
		ID        string `json:"trash_id"`
		Type      string `json:"type"`
		Qualities []struct {
			Name      string  `json:"quality"`
			Min       float64 `json:"min"`
			Preferred float64 `json:"preferred"`
			Max       float64 `json:"max"`
		} `json:"qualities"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Preset{}, err
	}
	if err := require(raw.ID != "", "trash_id"); err != nil {
		return Preset{}, err
	}
	if err := require(raw.Type != "", "type"); err != nil {
		return Preset{}, err
	}
	preset := Preset{ID: raw.ID, Type: raw.Type}
	for _, quality := range raw.Qualities {
		if err := require(quality.Name != "", "qualities quality"); err != nil {
			return Preset{}, err
		}
		preset.Qualities = append(preset.Qualities, Quality(quality))
	}
	return preset, nil
}

func decodeNaming(app string, data []byte) (map[string]map[string]string, error) {
	if app == "radarr" {
		var raw struct {
			File map[string]string `json:"file"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, err
		}
		return map[string]map[string]string{"movie": raw.File}, nil
	}
	var raw struct {
		Season   map[string]string            `json:"season"`
		Episodes map[string]map[string]string `json:"episodes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	return map[string]map[string]string{
		"season": raw.Season, "episodes.standard": raw.Episodes["standard"],
		"episodes.daily": raw.Episodes["daily"], "episodes.anime": raw.Episodes["anime"],
	}, nil
}

func require(ok bool, field string) error {
	if !ok {
		return fmt.Errorf("missing %s", field)
	}
	return nil
}
