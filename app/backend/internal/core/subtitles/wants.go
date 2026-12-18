package subtitles

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

// Want identifies a full or forced subtitle in one language.
type Want struct {
	Language string
	Forced   bool
}

// Wanted computes a video's wants from its title's effective original language.
func Wanted(languages library.Languages, originalLanguage string, fileAddedAt, now time.Time) []Want {
	if originalLanguage != languages.Native {
		if languages.Foreign == languages.Native {
			return []Want{{Language: languages.Foreign}}
		}
		return []Want{{Language: languages.Foreign}, {Language: languages.Native}}
	}
	if now.Before(fileAddedAt.Add(7 * 24 * time.Hour)) {
		return []Want{{Language: languages.Native, Forced: true}}
	}
	return nil
}

// sidecarPath is where a subtitle meeting want is written beside videoPath. Keep in sync with
// ListMissing in queries.sql.
func sidecarPath(videoPath string, want Want) string {
	path := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + "." + want.Language
	if want.Forced {
		path += ".forced"
	}
	return path + ".srt"
}

// Missing returns unmet wants, or none while the video has no probe snapshot.
func Missing(wants []Want, snapshot *ffprobe.Snapshot, files []library.SubtitleFile) []Want {
	if snapshot == nil || len(wants) == 0 {
		return nil
	}
	var missing []Want
nextWant:
	for _, want := range wants {
		for _, track := range snapshot.Tracks {
			if track.Kind == "subtitle" && track.Forced == want.Forced && library.NormalizeLanguage(track.Language) == want.Language {
				continue nextWant
			}
		}
		for _, file := range files {
			if file.Verdict != "invalid" && file.Language == want.Language && file.Forced == want.Forced {
				continue nextWant
			}
		}
		missing = append(missing, want)
	}
	return missing
}
