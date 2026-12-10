// Package trash downloads the TRaSH Guides repository and decodes the parts of it that Radarr and
// Sonarr profiles are synced from. It returns the guide's own types and knows nothing about
// Armadarr's domain.
package trash

import "encoding/json"

// Guide is the decoded guide at one commit of the TRaSH Guides repository.
type Guide struct {
	// Commit is the comment of the archive's global pax header, the commit the archive was cut at.
	Commit string
	// Movie holds the guide's Radarr files, and Series its Sonarr files.
	Movie  Kind
	Series Kind
}

// Kind is the guide of one media kind. Profiles, Formats and Groups are keyed by TRaSH ID;
// Presets are keyed by type (such as "sqp-streaming").
type Kind struct {
	Profiles map[string]Profile
	Formats  map[string]Format
	Groups   map[string]Group
	Presets  map[string]Preset
	// Naming holds the file, season and episode templates, indexed by slot and guide key.
	Naming map[string]map[string]string
}

// Profile is a quality profile of docs/json/<app>/quality-profiles.
type Profile struct {
	ID          string
	Name        string
	Description string
	// ScoreSet names the trash_scores entry that scores a format in this profile. It is empty when
	// the guide gives the profile none, so formats score from their default entry.
	ScoreSet              string
	UpgradeAllowed        bool
	Cutoff                string
	MinFormatScore        int
	CutoffFormatScore     int
	MinUpgradeFormatScore int
	// Language is Radarr's language of the profile, such as "Original". Sonarr profiles have none.
	Language string
	// Items are the qualities and quality groups, highest priority first, as the guide lists them.
	Items []Item
	// FormatItems maps a custom format's name to its trash_id, for every format the profile scores.
	FormatItems map[string]string
}

// Item is a quality, or a quality group when Items is not empty.
type Item struct {
	Name    string `json:"name"`
	Allowed bool   `json:"allowed"`
	// Items are the names of the qualities a group holds.
	Items []string `json:"items"`
}

// Format is a custom format of docs/json/<app>/cf.
type Format struct {
	ID          string
	Name        string
	Description string
	// Scores maps a score set to the format's score in it. The "default" entry applies to a
	// profile whose score set the format does not list.
	Scores map[string]int
	// Specifications is the guide's specifications array, byte for byte.
	Specifications  json.RawMessage
	IncludeInRename bool
}

// Group is a custom format group of docs/json/<app>/cf-groups.
type Group struct {
	ID          string
	Name        string
	Description string
	// Default is true when the guide's default is the string "true".
	Default bool
	Formats []GroupFormat
	// Profiles are the trash_ids of the profiles that include the group, sorted.
	Profiles []string
}

// GroupFormat is a custom format listed by a group.
type GroupFormat struct {
	ID       string
	Name     string
	Required bool
	// Default is true when the guide gives the format default: true.
	Default bool
}

// Preset is a quality size preset of docs/json/<app>/quality-size.
type Preset struct {
	ID        string
	Type      string
	Qualities []Quality
}

// Quality is the size limits of one quality, in the guide's unit (MB per minute).
type Quality struct {
	Name      string
	Min       float64
	Preferred float64
	Max       float64
}
