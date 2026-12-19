package subtitles

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

// Want identifies a full or forced subtitle in one language.
type Want struct {
	Language string
	Forced   bool
}

// Wanted computes a video's wants from its title's effective original language. Keep full wants in
// sync with ListMissing in queries.sql.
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

// sidecarPath is where a subtitle meeting want is written beside videoPath.
func sidecarPath(videoPath string, want Want) string {
	path := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + "." + want.Language
	if want.Forced {
		path += ".forced"
	}
	return path + ".srt"
}

// Ready reports whether file can miss subtitles: it is probed and transcoding has decided it, so
// its embedded tracks are gone or final. Keep in sync with ListMissing in queries.sql.
func Ready(file *library.MediaFile) bool { return file.Snapshot != nil && !file.TranscodePending }

// Missing returns the wants no sidecar meets. Embedded tracks never meet a want: transcoding
// extracts or drops them. Keep the sidecar match in sync with ListMissing in queries.sql.
func Missing(wants []Want, files []library.SubtitleFile) []Want {
	var missing []Want
nextWant:
	for _, want := range wants {
		for _, file := range files {
			if file.Verdict != "invalid" && file.Language == want.Language && file.Forced == want.Forced {
				continue nextWant
			}
		}
		missing = append(missing, want)
	}
	return missing
}
