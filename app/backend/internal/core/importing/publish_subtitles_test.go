package importing

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func TestPublishSkipsSparseFullTorrentSubtitle(t *testing.T) {
	const stem = "Film.2000.1080p.BluRay-GRP"
	const name = stem + ".mkv"
	fixture := newPublisher(t, library.MediaMovie, name)
	fixture.exec(t, `UPDATE movies SET original_language='ja' WHERE id=1`)
	// A real two-hour video with very few frames keeps the end-to-end fixture cheap.
	output, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", //nolint:gosec // Generate media at a path owned by this test.
		"-f", "lavfi", "-i", "color=size=16x16:rate=1/60:duration=7200",
		"-f", "lavfi", "-i", "sine=duration=2", "-c:v", "libx264", "-bf", "0", "-c:a", "aac",
		"-metadata:s:a:0", "language=jpn", filepath.Join(fixture.downloads, name)).CombinedOutput()
	if err != nil {
		t.Fatalf("create media: %v: %s", err, output)
	}
	subtitle := func(count int, language string) string {
		cues := make([]transcoding.Cue, count)
		for i := range cues {
			start := time.Duration(i*20) * time.Second
			cues[i] = transcoding.Cue{Number: i + 1, Start: start, End: start + 4*time.Second, Text: fmt.Sprintf("Line %d", i+1)}
		}
		name := stem + "." + language + ".srt"
		writeImportFixture(t, filepath.Join(fixture.downloads, name), string(transcoding.FormatSRT(cues)))
		return name
	}
	english, german := subtitle(12, "en"), subtitle(360, "de")
	fixture.inspect(t, name, english, german)
	pubCheck(t, fixture.process(t.Context(), fixture.w, nil))
	movie, err := fixture.catalog.GetMovie(t.Context(), 1)
	pubCheck(t, err)
	if movie.File == nil || filepath.Ext(movie.File.Path) != ".mp4" {
		t.Fatalf("no rewritten video: %+v", movie.File)
	}
	subs := movie.File.Subtitles
	if len(subs) != 1 || subs[0].Path != strings.TrimSuffix(movie.File.Path, ".mp4")+".de.srt" || subs[0].Origin != "external" || subs[0].Verdict != "" {
		t.Fatalf("published subtitles: %+v", subs)
	}
	fixture.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import'`, 0)
}

func TestPublishNormalizesFullSubRipWithoutChangingSeeding(t *testing.T) {
	const (
		stem   = "Film.2000.1080p.BluRay-GRP"
		full   = "1\n00:00:00,100 --> 00:00:01,500\n"
		sdh    = full + "[DOOR SLAMS] JOHN: Get down!\n\n"
		plain  = full + "Unannotated dialogue\n\n"
		forced = "1\n00:00:00,100 --> 00:00:00,300\n[SIGN: Exit]\n\n"
	)
	for _, test := range []struct {
		name, plain, want string
		extracted         bool
	}{
		{name: "strip", want: "Get down!"},
		{name: "prefer plain", plain: plain, want: "Unannotated dialogue"},
		{name: "invalid plain does not win", plain: forced, want: "Get down!"},
		{name: "prefer extracted", extracted: true, want: "[DOOR SLAMS] Native extraction"},
	} {
		t.Run(test.name, func(t *testing.T) {
			name := stem + ".mp4"
			if test.extracted {
				name = stem + ".mkv"
			}
			fixture := newPublisher(t, library.MediaMovie, name)
			ctx := t.Context()
			pubCheck(t, fixture.catalog.UpdateMediaManagement(ctx, library.MediaManagement{ImportMode: library.ImportModeHardlink}))
			args := []string{"-c:a", "aac"}
			if test.extracted {
				fixture.exec(t, `UPDATE movies SET original_language='ja' WHERE id=1`)
				embedded := filepath.Join(t.TempDir(), "embedded.srt")
				writeImportFixture(t, embedded, full+"[DOOR SLAMS] Native extraction\n\n")
				args = []string{"-i", embedded, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-c:a", "aac", "-c:s", "srt", "-metadata:s:s:0", "language=eng"}
			}
			encodeDownload(t, filepath.Join(fixture.downloads, name), args...)
			files := []string{name, stem + ".en.sdh.srt", stem + ".de.forced.srt"}
			annotatedSource := filepath.Join(fixture.downloads, files[1])
			forcedSource := filepath.Join(fixture.downloads, files[2])
			writeImportFixture(t, annotatedSource, sdh)
			writeImportFixture(t, forcedSource, forced)
			plainSource := filepath.Join(fixture.downloads, stem+".en.srt")
			if test.plain != "" {
				writeImportFixture(t, plainSource, test.plain)
				files = append(files, filepath.Base(plainSource))
			}
			fixture.inspect(t, files...)
			pubCheck(t, fixture.process(ctx, fixture.w, nil))
			movie, err := fixture.catalog.GetMovie(ctx, 1)
			pubCheck(t, err)
			if movie.File == nil || len(movie.File.Subtitles) != 2 {
				t.Fatalf("published file: %+v", movie.File)
			}
			for _, sub := range movie.File.Subtitles {
				installed, err := os.Stat(sub.Path)
				pubCheck(t, err)
				if !sub.MatchesIdentity(library.IdentifyFile(installed)) || sub.Verdict != "" {
					t.Fatalf("row does not store the installed identity with no verdict: %+v", sub)
				}
				switch sub.Language {
				case "en":
					origin := "external"
					if test.extracted {
						origin = "extracted"
					}
					if sub.Path != filepath.Join(fixture.titlePath, "Film AAC.en.srt") || sub.Origin != origin || sub.HearingImpaired || !strings.Contains(string(fixtureBytes(t, sub.Path)), test.want) {
						t.Fatalf("published English subtitle: %+v", sub)
					}
					if !test.extracted {
						source := annotatedSource
						if test.plain == plain {
							source = plainSource
						}
						original, err := os.Stat(source)
						pubCheck(t, err)
						if os.SameFile(original, installed) != (test.plain == plain) {
							t.Fatal("changed bytes must be private; an unchanged winner must retain the source inode")
						}
						assertSourceBytes(t, sub.Path, full+test.want+"\n\n")
					}
				case "de":
					original, err := os.Stat(forcedSource)
					pubCheck(t, err)
					if !sub.Forced || !os.SameFile(original, installed) {
						t.Fatalf("forced subtitle lost flags or inode: %+v", sub)
					}
					assertSourceBytes(t, sub.Path, forced)
				default:
					t.Fatalf("unexpected subtitle: %+v", sub)
				}
			}
			assertSourceBytes(t, annotatedSource, sdh)
			fixture.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import'`, 0)
		})
	}
}

func TestImportCannotRetireAnUnownedSidecar(t *testing.T) {
	const name = "Film.2000.1080p.BluRay-GRP.mp4"
	for _, scenario := range []string{"legacy identity", "same stat different inode", "untracked"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newPublisher(t, library.MediaMovie, name)
			old, sub := fixture.oldRelease(t, "Film AAC.mp4", "HDTV-720p", false)
			oldVideo, err := os.Stat(old)
			pubCheck(t, err)
			original, err := os.Stat(sub)
			pubCheck(t, err)
			switch scenario {
			case "legacy identity":
				fixture.exec(t, `UPDATE subtitle_files SET device=NULL,inode=NULL WHERE path=$1`, sub)
			case "same stat different inode":
				replacement := filepath.Join(fixture.titlePath, "replacement")
				writeImportFixture(t, replacement, "new subtitle")
				pubCheck(t, os.Chtimes(replacement, original.ModTime(), original.ModTime()))
				pubCheck(t, os.Rename(replacement, sub))
			case "untracked":
				fixture.exec(t, `DELETE FROM subtitle_files WHERE path=$1`, sub)
			}
			encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
			video := fixture.inspect(t, name)
			reason, err := fixture.publish(t.Context(), fixture.w, video)
			if err == nil || reason != "import_failed" {
				t.Fatalf("published against an unowned subtitle: %s, %v", reason, err)
			}
			current, err := os.Stat(old)
			pubCheck(t, err)
			if !os.SameFile(current, oldVideo) {
				t.Fatal("replaced the library video")
			}
			if scenario == "same stat different inode" {
				assertSourceBytes(t, sub, "new subtitle")
			} else {
				assertSourceBytes(t, sub, "old subtitle")
			}
			fixture.count(t, `SELECT count(*) FROM history WHERE event='imported'`, 0)
		})
	}
}

func TestImportRuntimeFailureOnRewrittenVideoHoldsImport(t *testing.T) {
	const stem = "Film.2000.1080p.BluRay-GRP"
	const name = stem + ".mkv"
	const sidecar = stem + ".en.srt"
	fixture := newPublisher(t, library.MediaMovie, name)
	encodeDownload(t, filepath.Join(fixture.downloads, name), "-c:a", "aac")
	writeImportFixture(t, filepath.Join(fixture.downloads, sidecar), "1\n00:00:00,100 --> 00:00:01,500\nDialogue\n\n")
	fixture.inspect(t, name, sidecar)
	// Fail only the presentation probe of the prepared MP4. The input MKV and
	// output stream/duration probes still work, so only the correct clock fails.
	probe, err := exec.LookPath("ffprobe")
	pubCheck(t, err)
	t.Setenv("IMPORT_TEST_FFPROBE", probe)
	dir := t.TempDir()
	const shim = `#!/bin/sh
case " $* " in
  *start_time*)
    report=$("$IMPORT_TEST_FFPROBE" -v error -protocol_whitelist fd -of default=nw=1:nk=1 -show_entries format=format_name -i fd:) || exit $?
    case "$report" in mov,mp4,*) exit 23 ;; esac
    ;;
esac
exec "$IMPORT_TEST_FFPROBE" "$@"
`
	pubCheck(t, os.WriteFile(filepath.Join(dir, "ffprobe"), []byte(shim), 0o700)) //nolint:gosec // Executable only by the fixture owner.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	pubCheck(t, fixture.process(t.Context(), fixture.w, nil))
	fixture.count(t, `SELECT count(*) FROM issues WHERE source='downloads.import' AND reason='transcode_failed' AND params->>'error' LIKE 'measure presentation runtime:%exit status 23%'`, 1)
	fixture.count(t, `SELECT count(*) FROM media_files`, 0)
	fixture.count(t, `SELECT count(*) FROM file_publications`, 0)
}
