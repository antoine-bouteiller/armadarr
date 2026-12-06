package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTitleInventoryStaysWithinItsDepthAndRejectsEscapingLinks(t *testing.T) {
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeScanFile(t, parent, "Show/top.mp4")
	writeScanFile(t, parent, "Show/Season 01/episode.MKV")
	writeScanFile(t, parent, "Show/Season 01/Disc/hidden.mkv")
	writeScanFile(t, parent, "Show/Featurettes/making.mkv")
	writeScanFile(t, parent, "Show/.DS_Store")
	writeScanFile(t, parent, "Show/Season 01/Thumbs.db")
	outside := writeScanFile(t, t.TempDir(), "outside.mkv")

	root, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	title := filepath.Join(parent, "Show")
	folder, err := openScanDir(root, "Show")
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	for _, tc := range []struct {
		kind MediaKind
		want []string
	}{
		{MediaMovie, []string{filepath.Join(title, "top.mp4")}},
		{MediaSeries, []string{filepath.Join(title, "Season 01", "episode.MKV"), filepath.Join(title, "top.mp4")}},
	} {
		files, err := inventoryTitle(folder, tc.kind)
		var paths []string
		for _, file := range files {
			paths = append(paths, file.path)
		}
		if err != nil || !slices.Equal(paths, tc.want) {
			t.Fatalf("%s inventory paths %v, err %v; want %v", tc.kind, paths, err, tc.want)
		}
	}
	if err := os.Symlink(outside, filepath.Join(title, "Season 01", "escape.mkv")); err != nil {
		t.Fatal(err)
	}
	if files, err := inventoryTitle(folder, MediaSeries); err == nil || len(files) != 0 {
		t.Fatalf("escaped series: got files %v, err %v", files, err)
	}
}

func writeScanFile(t *testing.T, root, relative string) string {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSidecarNamesRequireOneLanguageAndAColocatedVideo(t *testing.T) {
	const video = "/movies/Life of Pi/Life of Pi.mkv"
	for _, tc := range []struct {
		subtitle string
		want     subtitleName
	}{
		{"Life of Pi.fr.forced.SRT", subtitleName{language: "fr", forced: true}},
		{"Life of Pi.default.POR-BR.sdh.ass", subtitleName{language: "pt", hearingImpaired: true}},
		{"Life of Pi.fre.cc.vtt", subtitleName{language: "fr", hearingImpaired: true}},
		{"Life of Pi.en.fr.srt", subtitleName{}},
		{"Life of Pi.forced.srt", subtitleName{}},
		{"Life of Pi.srt", subtitleName{}},
		{"Life of Pi.zzz.srt", subtitleName{}},
		{"Life of Pi.en.jpeg", subtitleName{}},
		{"other/Life of Pi.en.srt", subtitleName{}},
	} {
		got, ok := parseSidecar(video, filepath.Join(filepath.Dir(video), tc.subtitle))
		if got != tc.want || ok != (tc.want.language != "") {
			t.Errorf("%s: got %+v, %v, want %+v", tc.subtitle, got, ok, tc.want)
		}
	}
}
