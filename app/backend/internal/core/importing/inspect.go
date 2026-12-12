package importing

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

type inspection struct {
	Files      []inspectedVideo
	Issues     []inspectionIssue
	EpisodeIDs []int32
	Conclusive bool
}

type inspectedVideo struct {
	Source sourceFile
	fileMatch
	Sidecars []inspectedSidecar
}

type inspectedSidecar struct {
	Source                  sourceFile
	Language, Extension     string
	Forced, HearingImpaired bool
}

type inspectionIssue struct {
	Name, Reason string
	Err          error
}

// inspectManifest only considers listed files. An assignment value of zero denotes
// the linked movie; a nonzero value identifies one episode of the linked series.
func inspectManifest(downloadRoot string, manifest downloadclients.Manifest, catalog *grabbing.Catalog, movieID, seriesID int32, assignments map[string]int32) (inspection, error) {
	if len(manifest.Files) == 0 {
		return inspection{}, fmt.Errorf("empty download manifest")
	}
	companions := make(map[string][]downloadclients.ManifestFile)
	for _, file := range manifest.Files {
		if file.Progress != 1 {
			if file.Priority > 0 {
				return inspection{}, fmt.Errorf("incomplete wanted manifest file %q", file.Name)
			}
			continue
		}
		if validSourceName(file.Name) && !library.IsScanVideo(file.Name) {
			dir := filepath.Dir(file.Name)
			companions[dir] = append(companions[dir], file)
		}
	}
	save, err := openDownloadSavePath(downloadRoot, manifest.SavePath)
	if err != nil {
		return inspection{}, err
	}
	defer save.Close()
	matcher, err := newFileMatcher(catalog, movieID, seriesID)
	if err != nil {
		return inspection{}, err
	}
	result := inspection{Conclusive: true, EpisodeIDs: []int32{}}
videoFiles:
	for _, file := range manifest.Files {
		if file.Priority <= 0 || !isImportVideo(file.Name) {
			continue
		}
		source, err := captureSource(save, file.Name, file.Size)
		if err != nil {
			result.Issues = append(result.Issues, inspectionIssue{Name: file.Name, Reason: failedFile, Err: err})
			if !validSourceName(file.Name) {
				continue
			}
		}
		var assignment *int32
		if id, assigned := assignments[file.Name]; assigned {
			assignment = &id
		}
		match, reason := matcher.match(filepath.Join(save.Name(), file.Name), assignment)
		// A safe name can reserve a matched episode even if the source cannot be published.
		if reason == "" && match.Episode != nil {
			result.EpisodeIDs = append(result.EpisodeIDs, match.Episode.ID)
		}
		if reason == unmatchedFile || reason == ambiguousFile {
			result.Conclusive = false
		}
		if err != nil {
			continue
		}
		if reason != "" {
			result.Issues = append(result.Issues, inspectionIssue{Name: file.Name, Reason: reason})
			continue
		}
		video := inspectedVideo{Source: source, fileMatch: match}
		for _, sidecar := range companions[filepath.Dir(file.Name)] {
			lang, forced, hearingImpaired, ok := library.ParseScanSidecar(file.Name, sidecar.Name)
			if !ok {
				continue
			}
			src, err := captureSource(save, sidecar.Name, sidecar.Size)
			if err != nil {
				if sidecar.Priority <= 0 || sidecarIsUnsafe(err) {
					continue
				}
				// Retry addresses the video, not the subtitle that prevented publication.
				result.Issues = append(result.Issues, inspectionIssue{Name: file.Name, Reason: failedFile, Err: fmt.Errorf("subtitle %q: %w", sidecar.Name, err)})
				continue videoFiles
			}
			video.Sidecars = append(video.Sidecars, inspectedSidecar{Source: src, Language: lang, Extension: filepath.Ext(sidecar.Name), Forced: forced, HearingImpaired: hearingImpaired})
		}
		result.Files = append(result.Files, video)
	}
	slices.Sort(result.EpisodeIDs)
	result.EpisodeIDs = slices.Compact(result.EpisodeIDs)
	return result, nil
}

func sidecarIsUnsafe(err error) bool {
	return errors.Is(err, errNotRegularSource) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR)
}

func isImportVideo(name string) bool {
	if !library.IsScanVideo(name) {
		return false
	}
	for part := range strings.SplitSeq(filepath.Dir(name), "/") {
		if library.IsPlexExtras(part) || strings.EqualFold(part, "sample") || strings.EqualFold(part, "samples") {
			return false
		}
	}
	stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	for _, token := range strings.FieldsFunc(stem, func(r rune) bool { return strings.ContainsRune(" ._()-[]", r) }) {
		if strings.EqualFold(token, "sample") {
			return false
		}
	}
	return true
}
