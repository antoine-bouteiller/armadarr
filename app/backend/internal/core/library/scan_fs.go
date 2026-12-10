package library

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/text/language"
)

// scanFile is an inventoried regular file. info retains disk time precision; PostgreSQL
// timestamps store only microseconds.
type scanFile struct {
	path string
	info fs.FileInfo
}

// openScanRoot walks a registered absolute path without trusting symlink components. A
// registered path is already canonical; a replaced component makes the root unavailable.
func openScanRoot(path string) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, fmt.Errorf("invalid registered root %q", path)
	}
	root, err := os.OpenRoot(string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(strings.TrimPrefix(path, string(filepath.Separator)), string(filepath.Separator)) {
		if name == "" {
			continue
		}
		next, err := openScanDir(root, name)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

// openScanDir only opens a direct directory child. Check its identity before using the handle,
// as OpenRoot may follow a symlink installed after Lstat.
func openScanDir(parent *os.Root, name string) (*os.Root, error) {
	if !directName(name) {
		return nil, fmt.Errorf("not a direct folder name: %q", name)
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, fmt.Errorf("not a directory: %q", filepath.Join(parent.Name(), name))
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := dir.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		_ = dir.Close()
		return nil, fmt.Errorf("directory changed while opening: %q", filepath.Join(parent.Name(), name))
	}
	return dir, nil
}

func directName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.IsLocal(name) && filepath.Base(name) == name
}

func inspectTitleInventory(root *os.Root, name string, kind MediaKind, expected fs.FileInfo) ([]scanFile, error) {
	title, err := openScanDir(root, name)
	if err != nil {
		return nil, err
	}
	defer title.Close()
	current, err := title.Stat(".")
	if err != nil || !os.SameFile(expected, current) {
		return nil, fmt.Errorf("title folder changed while opening: %q", title.Name())
	}
	return inventoryTitle(title, kind)
}

// inventoryTitle returns the whole allowed inventory, in path order, or no files on an
// incomplete read. Removal previews can use the same inventory and parseSidecar rules.
func inventoryTitle(title *os.Root, kind MediaKind) ([]scanFile, error) {
	files, err := inventoryFiles(title, kind == MediaSeries, nil)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(files, func(a, b scanFile) int { return strings.Compare(a.path, b.path) })
	return files, nil
}

func inventoryFiles(dir *os.Root, descend bool, files []scanFile) ([]scanFile, error) {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if ignoredScanName(name) {
			continue
		}
		info, err := dir.Lstat(name)
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			if descend && !plexExtras(name) {
				child, err := openScanDir(dir, name)
				if err != nil {
					return nil, err
				}
				files, err = inventoryFiles(child, false, files)
				_ = child.Close()
				if err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := checkScanFile(dir, name, info); err != nil {
			return nil, err
		}
		files = append(files, scanFile{path: filepath.Join(dir.Name(), name), info: info})
	}
	return files, nil
}

func checkScanFile(dir *os.Root, name string, info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular file: %q", filepath.Join(dir.Name(), name))
	}
	// Do not read video data; verify the regular file is readable. NONBLOCK avoids hanging
	// if the name was concurrently replaced by a FIFO.
	file, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil || !sameScanFile(info, current) {
		return fmt.Errorf("file changed while opening: %q", filepath.Join(dir.Name(), name))
	}
	return nil
}

func sameScanFile(a, b fs.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func ignoredScanName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.EqualFold(name, "Thumbs.db") || strings.EqualFold(name, "desktop.ini")
}

func plexExtras(name string) bool {
	switch strings.ToLower(name) {
	case "extras", "featurettes", "behind the scenes", "deleted scenes", "interviews", "scenes", "shorts", "trailers", "other":
		return true
	}
	return false
}

func isScanVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".wmv", ".webm":
		return true
	}
	return false
}

type subtitleName struct {
	language                string
	forced, hearingImpaired bool
}

func parseSidecar(videoPath, subtitlePath string) (subtitleName, bool) {
	ext := filepath.Ext(subtitlePath)
	switch strings.ToLower(ext) {
	case ".srt", ".ass", ".ssa", ".vtt", ".sup":
	default:
		return subtitleName{}, false
	}
	prefix := strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + "."
	tokens, found := strings.CutPrefix(strings.TrimSuffix(subtitlePath, ext), prefix)
	if !found {
		return subtitleName{}, false
	}
	var result subtitleName
	var ambiguousHindiTokens int
	for token := range strings.SplitSeq(strings.ToLower(tokens), ".") {
		switch token {
		case "forced":
			result.forced = true
		case "sdh", "cc":
			result.hearingImpaired = true
		case "hi":
			ambiguousHindiTokens++
		case "default":
			// Accepted in names. The sidecar schema has no default disposition.
		default:
			if result.language != "" {
				return subtitleName{}, false
			}
			result.language = NormalizeLanguage(token)
			if result.language == "" {
				return subtitleName{}, false
			}
		}
	}
	// "hi" is both the hearing-impaired flag and the code for Hindi. It denotes
	// Hindi when there is no other language, and a flag alongside another language.
	if ambiguousHindiTokens > 0 && result.language == "" {
		result.language = "hi"
		ambiguousHindiTokens--
	}
	if result.language == "" {
		return subtitleName{}, false
	}
	result.hearingImpaired = result.hearingImpaired || ambiguousHindiTokens > 0
	return result, true
}

// ISO 639-2 bibliographic spellings that differ from the terminology spellings.
var bibliographicLanguage = map[string]string{
	"alb": "sq", "arm": "hy", "baq": "eu", "bur": "my", "chi": "zh", "cze": "cs",
	"dut": "nl", "fre": "fr", "geo": "ka", "ger": "de", "gre": "el", "ice": "is",
	"mac": "mk", "mao": "mi", "may": "ms", "per": "fa", "rum": "ro", "slo": "sk",
	"tib": "bo", "wel": "cy",
}

// NormalizeLanguage returns the two-letter sidecar language, or empty for an unknown tag.
func NormalizeLanguage(token string) string {
	code, region, hasRegion := strings.Cut(strings.ToLower(token), "-")
	if len(code) != 2 && len(code) != 3 {
		return ""
	}
	if hasRegion {
		if len(region) != 2 && len(region) != 3 {
			return ""
		}
		if _, err := language.ParseRegion(region); err != nil {
			return ""
		}
	}
	if mapped, ok := bibliographicLanguage[code]; ok {
		return mapped
	}
	base, err := language.ParseBase(code)
	if err != nil || len(base.String()) != 2 {
		return ""
	}
	return base.String()
}

// BibliographicLanguage returns the ISO 639-2/B spelling of a normalized two-letter language.
func BibliographicLanguage(code string) string {
	for tag, normalized := range bibliographicLanguage {
		if normalized == code {
			return tag
		}
	}
	base, err := language.ParseBase(code)
	if err != nil {
		return ""
	}
	return base.ISO3()
}
