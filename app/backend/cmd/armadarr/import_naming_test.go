package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1"
	rpc "github.com/antoine-bouteiller/armadarr/app/backend/internal/gen/armadarr/v1/armadarrv1connect"
)

func TestImportUsesSelectedNamingAndRenamesOnlyAssociatedSubtitles(t *testing.T) {
	server := newImportServer(t, "movie")
	_, err := rpc.NewLibrarySettingsServiceClient(server.client).UpdateLanguages(t.Context(), &pb.UpdateLanguagesRequest{Languages: &pb.TitleLanguages{Native: "de", Foreign: "en"}})
	if err != nil {
		t.Fatal(err)
	}
	first, dir := server.movie(t, "Sundial", 123, "de")
	second, other := server.movie(t, "Waypoint", 124, "en")
	const stem = "Sundial.2020.1080p.BluRay.x264-GRP"
	const cue = "1\n00:00:00,100 --> 00:00:01,500\nEmbedded German\n\n"
	sub := filepath.Join(t.TempDir(), "embedded.srt")
	writeImportFile(t, sub, cue)
	importFFmpeg(t, filepath.Join(server.downloads, stem+".mkv"), "-i", sub, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:v", "libx264", "-bf", "0", "-c:a", "dca", "-strict", "-2", "-metadata:s:a:0", "language=ger", "-c:s", "srt", "-metadata:s:s:0", "language=ger", "-disposition:s:0", "forced", "-avoid_negative_ts", "disabled")
	// The unlisted French neighbor would match if the importer walked the directory.
	if err := os.Mkdir(filepath.Join(server.downloads, "Subs"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := []string{stem + ".mkv", stem + ".en.srt", stem + ".de.forced.srt", stem + ".srt", "Subs/" + stem + ".it.srt"}
	for _, name := range append(slices.Clone(files[1:]), stem+".fr.srt") {
		writeImportFile(t, filepath.Join(server.downloads, name), "external "+name)
	}
	server.torrent(t, testHash, stem, "movies", "uploading", files...)
	server.enable(t)
	server.wait(t, "first movie imported under the default naming key", func() bool { return server.item(t, testHash).GetLink().GetImported() })
	file := server.movieFile(t, first)
	const outputStem = "Sundial (2020) - [Bluray-1080p][AAC 1.0][x264]-GRP"
	originalPath := filepath.Join(dir, outputStem+".mp4")
	if file.GetPath() != originalPath {
		t.Fatalf("pinned standard movie name=%q, want %q", file.GetPath(), originalPath)
	}
	if len(file.GetSubtitleFiles()) != 2 {
		t.Fatalf("subtitle catalog=%v", file.GetSubtitleFiles())
	}
	expected := []string{originalPath}
	for _, sidecar := range file.GetSubtitleFiles() {
		lang := sidecar.GetLanguage()
		var suffix, origin, content string
		switch lang {
		case "de":
			suffix, origin, content = ".de.forced.srt", "extracted", cue
		case "en":
			suffix, origin, content = ".en.srt", "external", "external "+stem+".en.srt"
		default:
			t.Fatalf("unexpected subtitle: %v", sidecar)
		}
		path := filepath.Join(dir, outputStem+suffix)
		if sidecar.GetPath() != path || sidecar.GetOrigin() != origin || sidecar.GetForced() != (lang == "de") || sidecar.GetHearingImpaired() {
			t.Fatalf("wrong sidecar: %v", sidecar)
		}
		if got := strings.ReplaceAll(readImportFile(t, path), "\r\n", "\n"); got != content {
			t.Fatalf("%s contents=%q; want %q", path, got, content)
		}
		expected = append(expected, path)
	}
	slices.Sort(expected)
	if got := importInventory(t, dir); !slices.Equal(got, expected) {
		t.Fatalf("title files=%v; want %v", got, expected)
	}
	api := rpc.NewProfileSyncServiceClient(server.client)
	previous := waitProfileRun(t, api, time.Time{})
	selection, err := api.GetSyncSettings(t.Context(), &pb.GetSyncSettingsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	selection.Settings.Movie.MediaNaming.Movie = "original"
	saveProfileSelection(t, api, selection.GetSettings(), previous)
	const nextHash = "bb000000000000000000000000000000000000bb"
	const next = "Waypoint.2020.1080p.BluRay.x264-GRP.mp4"
	importFFmpeg(t, filepath.Join(server.downloads, next), "-c:v", "libx264", "-c:a", "aac", "-metadata:s:a", "language=eng")
	server.torrent(t, nextHash, next, "movies", "uploading", next)
	server.wait(t, "later movie using the original key", func() bool { return server.item(t, nextHash).GetLink().GetImported() })
	if got := server.movieFile(t, second).GetPath(); got != filepath.Join(other, next) {
		t.Fatalf("pinned original movie name=%q, want %q", got, next)
	}
	if got := server.movieFile(t, first).GetPath(); got != originalPath || !slices.Equal(importInventory(t, dir), expected) {
		t.Fatalf("earlier publication renamed by setting change: %s", got)
	}
	if issues := server.issues(t); len(issues) != 0 {
		t.Fatalf("unexpected import issues: %v", issues)
	}
	server.history(t, fmt.Sprintf("%s/M%d", testHash, first), fmt.Sprintf("%s/M%d", nextHash, second))
}
