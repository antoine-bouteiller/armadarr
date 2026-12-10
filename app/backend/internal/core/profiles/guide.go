package profiles

import "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"

// GuideIndex contains the selection options at a single guide commit. It does not hold the
// profile ladders or custom-format specifications used during sync.
type GuideIndex struct {
	Commit        string
	Movie, Series KindIndex
}

// KindIndex indexes the guide options of one media kind. Presets are keyed by type, other maps by TRaSH ID.
type KindIndex struct {
	Profiles map[string]GuideEntry
	Formats  map[string]GuideEntry
	Groups   map[string]trash.Group
	Presets  map[string]trash.Preset
	Naming   map[string]map[string]string // slot → guide key → template
}

// GuideEntry describes an option without its sync payload.
type GuideEntry struct {
	ID, Name, Description string
}

func indexKind(kind trash.Kind) KindIndex {
	index := KindIndex{
		Profiles: make(map[string]GuideEntry, len(kind.Profiles)),
		Formats:  make(map[string]GuideEntry, len(kind.Formats)),
		Groups:   kind.Groups, Presets: kind.Presets, Naming: kind.Naming,
	}
	for id, p := range kind.Profiles {
		index.Profiles[id] = GuideEntry{p.ID, p.Name, p.Description}
	}
	for id, f := range kind.Formats {
		index.Formats[id] = GuideEntry{f.ID, f.Name, f.Description}
	}
	return index
}
