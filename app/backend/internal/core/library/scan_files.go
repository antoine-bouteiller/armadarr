package library

import (
	"path/filepath"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
)

type catalogScanFile struct {
	id       int32
	path     string
	size     int64
	modified time.Time
	probed   bool
}

func (f catalogScanFile) matches(disk scanFile) bool {
	return f.size == disk.info.Size() && f.modified.Equal(disk.modifiedAt())
}

func (f scanFile) modifiedAt() time.Time { return f.info.ModTime().Truncate(time.Microsecond) }

type scanEpisode struct {
	parser.CatalogEpisode
	fileID *int32
}

type scanVideo struct {
	file       scanFile
	quality    parser.Quality
	group      string
	edition    string
	episodeIDs []int32
}

type scanFilePlan struct {
	keep           map[int32]bool
	freezeSidecars map[int32]bool
	add            []scanVideo
}

func planScanVideos(title scanTitle, path string, inventory []scanFile, current map[string]catalogScanFile, episodes []scanEpisode, issues scanIssues) scanFilePlan {
	plan := scanFilePlan{keep: map[int32]bool{}, freezeSidecars: map[int32]bool{}}
	var videos []scanFile
	for _, file := range inventory {
		if isScanVideo(file.path) {
			videos = append(videos, file)
		}
	}
	if title.kind == MediaMovie {
		if len(videos) > 1 {
			issues.set(path, "ambiguous", "More than one video in the movie folder")
			for _, file := range current {
				plan.keep[file.id] = true
			}
		} else if len(videos) == 1 {
			file := videos[0]
			old, exists := current[file.path]
			if exists && old.matches(file) {
				plan.keep[old.id] = true
				return plan
			}
			parsed, ok := parser.ParseMovie(filepath.Base(file.path))
			switch {
			case len(parsed.TimedOut) > 0:
				issues.set(file.path, "parse_timeout", "Timed out parsing the movie filename")
				for _, previous := range current {
					plan.keep[previous.id], plan.freezeSidecars[previous.id] = true, true
				}
			case ok:
				plan.add = append(plan.add, scanVideo{file: file, quality: parsed.Quality, group: parsed.ReleaseGroup, edition: parsed.Edition})
			default:
				plan.add = append(plan.add, scanVideo{file: file})
			}
		}
		return plan
	}

	// First retain unchanged rows and timeouts. Only these files get to keep their
	// existing claims, including claims whose episode numbers changed on refresh.
	catalog := make([]parser.CatalogEpisode, 0, len(episodes))
	for _, episode := range episodes {
		catalog = append(catalog, episode.CatalogEpisode)
	}
	var candidates []scanVideo
	for _, file := range videos {
		old, exists := current[file.path]
		if exists && old.matches(file) {
			plan.keep[old.id] = true
			continue
		}
		parsed, ok := parser.ParseEpisodePath(file.path)
		if len(parsed.TimedOut) > 0 {
			issues.set(file.path, "parse_timeout", "Timed out parsing the episode path")
			if exists {
				plan.keep[old.id], plan.freezeSidecars[old.id] = true, true
			}
			continue
		}
		ids, err := parser.MatchEpisodes(string(title.seriesType), parsed, catalog)
		if !ok || err != nil {
			issues.set(file.path, "unmatched_file", "File does not match the catalogued episodes")
			continue
		}
		candidates = append(candidates, scanVideo{file: file, quality: parsed.Quality, group: parsed.ReleaseGroup, episodeIDs: ids})
	}
	claimed := make(map[int32]bool, len(episodes))
	for _, episode := range episodes {
		if episode.fileID != nil && plan.keep[*episode.fileID] {
			claimed[episode.ID] = true
		}
	}
	for _, candidate := range candidates {
		conflict := false
		for _, id := range candidate.episodeIDs {
			conflict = conflict || claimed[id]
		}
		if conflict {
			issues.set(candidate.file.path, "ambiguous", "A named episode already has a video")
			continue
		}
		for _, id := range candidate.episodeIDs {
			claimed[id] = true
		}
		plan.add = append(plan.add, candidate)
	}
	return plan
}

type scanProbe struct {
	id   int32
	file scanFile
}
