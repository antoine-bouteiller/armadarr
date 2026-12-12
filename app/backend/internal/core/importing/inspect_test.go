package importing

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

func TestInspectActualPackFiles(t *testing.T) {
	root := canonicalTempDir(t)
	const content = "video bytes"
	files := []downloadclients.ManifestFile{
		importManifestFile("Show.S01/Show.S01E01.mkv", content),
		importManifestFile("Show.S01/Show.S01E02.mkv", content),
		importManifestFile("Show.S01/Show.S01E04.mkv", content),
		importManifestFile("Show.S01/Show.S01E05E06.mkv", content),
		importManifestFile("Show.S01/Show.S01E03.sample.mkv", content),
		importManifestFile("Show.S01/Samples/Show.S01E03.mkv", content),
		importManifestFile("Extras/Trailers/Show.S01E03.mkv", content),
		{Name: "Show.S01/Show.S01E03.mp4", Size: int64(len(content)), Priority: 0},
	}
	for _, file := range files {
		writeImportFixture(t, filepath.Join(root, file.Name), content)
	}
	pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: root + "/", Files: files}, fileMatchCatalog(), 0, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !pass.Conclusive || !slices.Equal(pass.EpisodeIDs, []int32{101, 102, 104}) || len(pass.Files) != 3 {
		t.Fatalf("got %d files, coverage %v, conclusive %t; want E01, E02 and E04 only", len(pass.Files), pass.EpisodeIDs, pass.Conclusive)
	}
	if len(pass.Issues) != 1 || pass.Issues[0].Name != "Show.S01/Show.S01E05E06.mkv" || pass.Issues[0].Reason != "multi_episode_file" {
		t.Fatalf("issues = %+v, want just the multi-episode file", pass.Issues)
	}
}

func TestInspectRejectsOnlyBadManifestFiles(t *testing.T) {
	root, outside := canonicalTempDir(t), canonicalTempDir(t)
	save := filepath.Join(root, "shared")
	const content = "video bytes"
	valid := importManifestFile("Show.S01E02.mkv", content)
	neighbor := filepath.Join(save, "Show.S01E03.mkv")
	target := filepath.Join(outside, "Show.S01E03.mkv")
	writeImportFixture(t, filepath.Join(save, valid.Name), content)
	writeImportFixture(t, neighbor, "unlisted video stays")
	writeImportFixture(t, target, content)
	writeImportFixture(t, filepath.Join(save, "Show.S01E04.mkv"), "wrong size")
	writeImportFixture(t, filepath.Join(root, "Show.S01E01.mkv"), content)
	if err := os.Symlink(target, filepath.Join(save, "Show.S01E06.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".", filepath.Join(save, "alias")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(valid.Name, filepath.Join(save, "Show.S01E05.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(save, "Show.S01E07.mkv"), 0o600); err != nil {
		t.Fatal(err)
	}
	const invalid = "Show.S01E01\x00.mkv"
	rejected := []string{
		"Show.S01E06.mkv", "Show.S01E04.mkv", "alias/Show.S01E02.mkv", "Show.S01E05.mkv",
		"../Show.S01E01.mkv", target, "sub/../Show.S01E03.mkv", invalid,
		"Show.S01E07.mkv", "Show.S01E01E03.mkv",
	}
	files := []downloadclients.ManifestFile{valid}
	for _, name := range rejected {
		files = append(files, importManifestFile(name, content))
	}
	pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: save, Files: files}, fileMatchCatalog(), 0, 10, map[string]int32{invalid: 101})
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Files) != 1 || pass.Files[0].Source.Name != valid.Name || pass.Files[0].Episode == nil || pass.Files[0].Episode.ID != 102 {
		t.Fatalf("publishable files = %+v, want only the listed regular E02", pass.Files)
	}
	if pass.Conclusive || !slices.Equal(pass.EpisodeIDs, []int32{102, 104, 105, 106}) {
		t.Errorf("coverage = %v, conclusive = %t; want E02, E04, E05 and E06 with unknown E07 unresolved", pass.EpisodeIDs, pass.Conclusive)
	}
	if len(pass.Issues) != len(rejected) {
		t.Fatalf("issues = %+v, want %d", pass.Issues, len(rejected))
	}
	for i, issue := range pass.Issues {
		if issue.Name != rejected[i] || issue.Reason != "import_failed" || issue.Err == nil {
			t.Errorf("issue %d = %+v, want import failure for %q", i, issue, rejected[i])
		}
	}
	assertSourceBytes(t, target, content)
	assertSourceBytes(t, neighbor, "unlisted video stays")
}

func TestInspectKeepsMatchWhenSourcePermissionIsDenied(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can open files without read permission")
	}
	root := canonicalTempDir(t)
	const name, content = "Show.S01E04.mkv", "video bytes"
	path := filepath.Join(root, name)
	writeImportFixture(t, path, content)
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	files := []downloadclients.ManifestFile{importManifestFile(name, content)}
	pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: root, Files: files}, fileMatchCatalog(), 0, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Files) != 0 || !pass.Conclusive || !slices.Equal(pass.EpisodeIDs, []int32{104}) {
		t.Errorf("inspection = %+v, want a conclusive E04 match without a publishable file", pass)
	}
	if len(pass.Issues) != 1 || pass.Issues[0].Name != name || pass.Issues[0].Reason != "import_failed" || !os.IsPermission(pass.Issues[0].Err) {
		t.Errorf("issues = %+v, want just the denied file's import failure", pass.Issues)
	}
}

func TestInspectRefusesUntrustedOrIncompletePass(t *testing.T) {
	parent := canonicalTempDir(t)
	root, other := filepath.Join(parent, "downloads"), filepath.Join(parent, "downloads2")
	const video, content = "Show.S01E04.mkv", "video bytes"
	writeImportFixture(t, filepath.Join(root, video), content)
	writeImportFixture(t, filepath.Join(other, video), content)
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	rootAlias := filepath.Join(parent, "download-alias")
	if err := os.Symlink(root, rootAlias); err != nil {
		t.Fatal(err)
	}
	files := []downloadclients.ManifestFile{importManifestFile(video, content)}
	incomplete := append(slices.Clone(files), downloadclients.ManifestFile{Name: "wanted.txt", Progress: .99, Priority: 1})
	for _, tc := range []struct {
		name, root, save string
		files            []downloadclients.ManifestFile
	}{
		{name: "empty list", root: root, save: root},
		{name: "incomplete wanted file", root: root, save: root, files: incomplete},
		{name: "root unset", save: root, files: files},
		{name: "absolute sibling with common prefix", root: root, save: other, files: files},
		{name: "relative save path", root: root, save: "downloads", files: files},
		{name: "save path is a symlink", root: root, save: alias, files: files},
		{name: "download root is a symlink", root: rootAlias, save: rootAlias, files: files},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pass, err := inspectManifest(tc.root, downloadclients.Manifest{SavePath: tc.save, Files: tc.files}, fileMatchCatalog(), 0, 10, nil)
			if err == nil || len(pass.Files) != 0 || len(pass.Issues) != 0 || len(pass.EpisodeIDs) != 0 || pass.Conclusive {
				t.Fatalf("inspection = %+v, %v; want a refused pass without partial results", pass, err)
			}
		})
	}
}

func TestInspectUnmatchedIsInconclusiveButKeepsActualMatches(t *testing.T) {
	root := canonicalTempDir(t)
	files := []downloadclients.ManifestFile{
		importManifestFile("Other.Show.S01E04.mkv", "other show"),
		importManifestFile("Show.S01E04.mkv", "show"),
	}
	writeImportFixture(t, filepath.Join(root, files[1].Name), "show")
	for _, reason := range []string{"import_failed", "unmatched_file"} {
		if reason == "unmatched_file" {
			writeImportFixture(t, filepath.Join(root, files[0].Name), "other show")
		}
		pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: root, Files: files}, fileMatchCatalog(), 0, 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		if pass.Conclusive || !slices.Equal(pass.EpisodeIDs, []int32{104}) || len(pass.Files) != 1 || pass.Files[0].Source.Name != files[1].Name {
			t.Fatalf("inspection = %+v, want only E04 and an inconclusive pass", pass)
		}
		if len(pass.Issues) != 1 || pass.Issues[0].Name != files[0].Name || pass.Issues[0].Reason != reason {
			t.Fatalf("issues = %+v, want %s for the other show", pass.Issues, reason)
		}
	}
}

func TestInspectOnlyCompleteListedSidecarsBesideVideo(t *testing.T) {
	root := canonicalTempDir(t)
	video := importManifestFile("X.mkv", "native German video")
	files := []downloadclients.ManifestFile{video}
	writeImportFixture(t, filepath.Join(root, video.Name), "native German video")
	for _, name := range []string{"X.en.srt", "X.de.forced.srt", "X.GER.cc.ASS", "X.srt", "Subs/X.it.srt", "X.en.de.srt", "X.fr.srt", "X.ko.srt"} {
		writeImportFixture(t, filepath.Join(root, name), name)
		file := importManifestFile(name, name)
		if name == "X.fr.srt" {
			continue
		}
		if name == "X.ko.srt" {
			file.Priority, file.Progress = 0, .99
		}
		files = append(files, file)
	}
	if err := os.Symlink("X.en.srt", filepath.Join(root, "X.es.srt")); err != nil {
		t.Fatal(err)
	}
	files = append(files, importManifestFile("X.es.srt", "X.en.srt"), downloadclients.ManifestFile{Name: "X.ja.srt", Size: 10, Priority: 0, Progress: 1})
	// Assignment allows a filename without a movie parse, as in an operator-resolved item.
	pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: root, Files: files}, fileMatchCatalog(), 1, 0, map[string]int32{"X.mkv": 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Files) != 1 || len(pass.Issues) != 0 {
		t.Fatalf("inspection = %+v, want a movie and no issues from skipped sidecars", pass)
	}
	want := []struct {
		name, language, ext     string
		forced, hearingImpaired bool
	}{
		{"X.en.srt", "en", ".srt", false, false},
		{"X.de.forced.srt", "de", ".srt", true, false},
		{"X.GER.cc.ASS", "de", ".ASS", false, true},
	}
	got := pass.Files[0].Sidecars
	if len(got) != len(want) {
		t.Fatalf("sidecars = %+v, want %d", got, len(want))
	}
	for i, expected := range want {
		actual := got[i]
		if actual.Source.Name != expected.name || actual.Language != expected.language || actual.Extension != expected.ext || actual.Forced != expected.forced || actual.HearingImpaired != expected.hearingImpaired {
			t.Errorf("sidecar %d = %+v, want %+v", i, actual, expected)
		}
		file, err := actual.Source.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil || string(data) != expected.name {
			t.Fatalf("source bytes = %q, %v; want %q", data, err, expected.name)
		}
	}
}

func TestInspectHoldsVideosWhoseWantedSubtitleFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can open files without read permission")
	}
	root := canonicalTempDir(t)
	files := []downloadclients.ManifestFile{
		importManifestFile("Show.S01E04.mkv", "video bytes"),
		importManifestFile("Show.S01E04.mp4", "other bytes"),
		importManifestFile("Show.S01E04.en.srt", "denied subtitle"),
		importManifestFile("Show.S01E01.mkv", "video bytes"),
		importManifestFile("Show.S01E01.en.srt", "grown subtitle"),
		importManifestFile("Show.S01E03.mkv", "video bytes"),
		importManifestFile("Show.S01E03.en.srt", "vanished subtitle"),
		importManifestFile("Show.S01E02.mkv", "video bytes"),
	}
	// The E03 subtitle is listed but absent from disk.
	for name, data := range map[string]string{
		"Show.S01E04.mkv": "video bytes", "Show.S01E04.mp4": "other bytes", "Show.S01E01.mkv": "video bytes",
		"Show.S01E03.mkv": "video bytes", "Show.S01E02.mkv": "video bytes",
		"Show.S01E04.en.srt": "denied subtitle", "Show.S01E01.en.srt": "grown subtitle after listing",
	} {
		writeImportFixture(t, filepath.Join(root, name), data)
	}
	if err := os.Chmod(filepath.Join(root, "Show.S01E04.en.srt"), 0o000); err != nil {
		t.Fatal(err)
	}
	pass, err := inspectManifest(root, downloadclients.Manifest{SavePath: root, Files: files}, fileMatchCatalog(), 0, 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Files) != 1 || pass.Files[0].Source.Name != "Show.S01E02.mkv" {
		t.Errorf("publishable files = %+v, want only E02, which has no subtitle", pass.Files)
	}
	if !pass.Conclusive || !slices.Equal(pass.EpisodeIDs, []int32{101, 102, 103, 104}) {
		t.Errorf("coverage = %v, conclusive = %t; want every held episode and a conclusive pass", pass.EpisodeIDs, pass.Conclusive)
	}
	// Each video is held under its own name, so its retry is independent of a sibling's.
	want := []struct{ video, subtitle string }{
		{"Show.S01E04.mkv", "Show.S01E04.en.srt"},
		{"Show.S01E04.mp4", "Show.S01E04.en.srt"},
		{"Show.S01E01.mkv", "Show.S01E01.en.srt"},
		{"Show.S01E03.mkv", "Show.S01E03.en.srt"},
	}
	if len(pass.Issues) != len(want) {
		t.Fatalf("issues = %+v, want %d", pass.Issues, len(want))
	}
	for i, expected := range want {
		issue := pass.Issues[i]
		if issue.Name != expected.video || issue.Reason != "import_failed" || issue.Err == nil || !strings.Contains(issue.Err.Error(), expected.subtitle) {
			t.Errorf("issue %d = %+v, want import failure for %q caused by %q", i, issue, expected.video, expected.subtitle)
		}
	}
	if !os.IsPermission(pass.Issues[0].Err) && !errors.Is(pass.Issues[0].Err, os.ErrPermission) {
		t.Errorf("issue 0 error = %v, want a permission error", pass.Issues[0].Err)
	}
}

func importManifestFile(name, data string) downloadclients.ManifestFile {
	return downloadclients.ManifestFile{Name: name, Size: int64(len(data)), Priority: 1, Progress: 1}
}
