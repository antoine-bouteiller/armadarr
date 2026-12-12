package transcoding

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func run(t *testing.T, binary string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, args...) //nolint:gosec // Test fixture tools.
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", binary, args, err, out)
	}
	return string(out)
}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // Test fixture paths.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func open(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // Test fixture paths.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func stageRoot(t *testing.T) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func executable(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func preparer(t *testing.T, binary string) *Preparer {
	t.Helper()
	return NewPreparer(ffprobe.New(executable(t, "ffprobe")), ffmpeg.New(binary))
}

func encode(t *testing.T, args ...string) {
	t.Helper()
	run(t, "ffmpeg", append([]string{"-v", "error", "-nostdin"}, args...)...)
}

func mainFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sub := filepath.Join(dir, "it.srt")
	write(t, sub, "1\n00:00:01,000 --> 00:00:02,000\nBuongiorno!\n\n")
	src := filepath.Join(dir, "Feature [年].mkv")
	encode(t, "-f", "lavfi", "-i", "testsrc2=size=32x32:rate=4:duration=4",
		"-f", "lavfi", "-i", "sine=sample_rate=48000:duration=4", "-i", sub,
		"-f", "lavfi", "-i", "color=size=32x32:rate=1:duration=1",
		"-map", "0", "-map", "3", "-map", "1", "-map", "1", "-map", "1", "-map", "1", "-map", "1", "-map", "2",
		"-c:v:0", "libx264", "-bf:v:0", "0", "-c:v:1", "mjpeg", "-c:a", "aac", "-c:a:0", "dca", "-strict", "-2", "-c:a:2", "ac3",
		"-metadata:s:a:0", "language=jpn", "-metadata:s:a:1", "language=ger", "-metadata:s:a:1", "title=German Commentary",
		"-metadata:s:a:2", "language=de", "-metadata:s:a:3", "language=ita", "-metadata:s:a:4", "language=eng",
		"-c:s", "ass", "-metadata:s:s:0", "language=ita", "-avoid_negative_ts", "disabled", src)
	return src
}

func packetHashes(t *testing.T, path, selector string) []string {
	t.Helper()
	var output struct {
		Packets []struct {
			Hash string `json:"data_hash"`
		}
	}
	raw := run(t, "ffprobe", "-v", "error", "-select_streams", selector, "-show_packets", "-show_entries", "packet=data_hash", "-show_data_hash", "sha256", "-of", "json", path)
	if err := json.Unmarshal([]byte(raw), &output); err != nil {
		t.Fatal(err)
	}
	var hashes []string
	for _, p := range output.Packets {
		if !strings.HasPrefix(p.Hash, "SHA256:") {
			t.Fatal("absent packet digest")
		}
		hashes = append(hashes, p.Hash)
	}
	return hashes
}

func checkTracks(t *testing.T, snap ffprobe.Snapshot, want ...string) {
	t.Helper()
	var got []string
	for _, track := range snap.Tracks {
		got = append(got, strings.Join([]string{track.Kind, track.Codec, track.Language}, "/"))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tracks = %v, want %v", got, want)
	}
}

func TestPreparesSelectedTracksWithoutChangingVideoPacketsOrSource(t *testing.T) {
	src := mainFixture(t)
	before := sha256.Sum256([]byte(read(t, src)))
	stage := stageRoot(t)
	p := preparer(t, executable(t, "ffmpeg"))
	result, err := p.PrepareFile(t.Context(), open(t, src), "ja", library.Languages{Native: "de", Foreign: "it"}, stage)
	if err != nil {
		t.Fatal(err)
	}
	checkTracks(t, result.Snapshot, "video/h264/und", "audio/aac/jpn", "audio/ac3/ger", "audio/aac/ita")
	actual := packetHashes(t, filepath.Join(stage.Name(), result.StagedMP4), "v:0")
	if len(actual) != 16 || !reflect.DeepEqual(actual, packetHashes(t, src, "v:0")) {
		t.Fatal("H.264 packet payloads changed")
	}
	if len(result.Sidecars) != 1 || result.Sidecars[0].Language != "it" || result.Sidecars[0].Forced {
		t.Fatal(result.Sidecars)
	}
	got := read(t, filepath.Join(stage.Name(), result.Sidecars[0].Path))
	if strings.ReplaceAll(got, "\r\n", "\n") != "1\n00:00:01,000 --> 00:00:02,000\nBuongiorno!\n\n" {
		t.Fatalf("extracted SRT = %q", got)
	}
	if sha256.Sum256([]byte(read(t, src))) != before {
		t.Fatal("source changed")
	}
	for _, name := range []string{result.StagedMP4, result.Sidecars[0].Path} {
		info, err := stage.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o040 == 0 {
			t.Fatalf("%s mode = %v, want group-readable", name, info.Mode().Perm())
		}
	}
}

func validationFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	sub := filepath.Join(dir, "german.srt")
	write(t, sub, "1\n00:00:01,000 --> 00:00:05,000\nGuten Tag\n\n2\n00:00:08,000 --> 00:00:09,000\nTschüss\n\n")
	src := filepath.Join(dir, "Feature.mkv")
	encode(t,
		"-f", "lavfi", "-i", "color=size=32x32:rate=2:duration=20",
		"-f", "lavfi", "-i", "sine=duration=20", "-i", sub,
		"-map", "0",
		"-map", "1",
		"-map", "1",
		"-map", "2",
		"-c:v", "libx264", "-bf", "0", "-c:a:0", "aac", "-c:a:1", "ac3",
		"-c:s", "srt",
		"-metadata:s:a:0", "language=jpn",
		"-metadata:s:a:1", "language=ger",
		"-metadata:s:s:0", "language=ger", "-avoid_negative_ts", "disabled", src)
	return src, sub
}

func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0o700); err != nil { //nolint:gosec // A test executable.
		t.Fatal(err)
	}
	return path
}

func checkEmptyStage(t *testing.T, stage *os.Root) {
	t.Helper()
	entries, err := fs.ReadDir(stage.FS(), ".")
	if err != nil || len(entries) != 0 {
		t.Fatalf("stage = %v, %v", entries, err)
	}
}

func TestRejectsUnpublishableOutputsDespiteSuccessfulExit(t *testing.T) {
	src, sub := validationFixture(t)
	before := sha256.Sum256([]byte(read(t, src)))
	stage := stageRoot(t)
	source := open(t, src)
	langs := library.Languages{Native: "de", Foreign: "de"}
	for _, tc := range []struct {
		name                string
		audio               []string
		options             []string
		srt, reason, codecs string
	}{
		{"no audio", nil, nil, sub, "tracks", "h264/und"},
		{"truncated", []string{"0:1", "0:2"}, []string{"-t", "10"}, sub, "duration", "h264/und aac/jpn ac3/ger"},
		{"swapped", []string{"0:2", "0:1"}, nil, sub, "audio", "h264/und ac3/ger aac/jpn"},
		{"missing tag", []string{"0:1", "0:2"}, []string{"-metadata:s:a:1", "language=de"}, sub, "language", "h264/und aac/jpn ac3/"},
		{"extra audio", []string{"0:1", "0:2", "0:1"}, nil, sub, "tracks", "h264/und aac/jpn ac3/ger aac/jpn"},
		{"empty SRT", []string{"0:1", "0:2"}, nil, "/dev/null", "cue", "h264/und aac/jpn ac3/ger"},
		{"missing SRT", []string{"0:1", "0:2"}, nil, sub, "Feature.de.srt", "h264/und aac/jpn ac3/ger"},
		{"malformed SRT", []string{"0:1", "0:2"}, nil, "invalid", "cue", "h264/und aac/jpn ac3/ger"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := filepath.Join(t.TempDir(), "bad.mp4")
			args := []string{"-i", src, "-map", "0:v"}
			for _, m := range tc.audio {
				args = append(args, "-map", m)
			}
			args = append(args, "-c", "copy")
			args = append(args, tc.options...)
			encode(t, append(args, bad)...)
			var observed struct {
				Streams []struct {
					Codec string `json:"codec_name"`
					Tags  struct{ Language string }
				}
				Format struct{ Duration string }
			}
			raw := run(t, "ffprobe", "-v", "error", "-show_entries", "format=duration:stream=codec_name:stream_tags=language", "-of", "json", bad)
			if err := json.Unmarshal([]byte(raw), &observed); err != nil {
				t.Fatal(err)
			}
			var codecs []string
			for _, s := range observed.Streams {
				codecs = append(codecs, s.Codec+"/"+s.Tags.Language)
			}
			if strings.Join(codecs, " ") != tc.codecs {
				t.Fatalf("fixture tracks: %s", raw)
			}
			seconds, err := strconv.ParseFloat(observed.Format.Duration, 64)
			if err != nil || (tc.name == "truncated" && (seconds < 9.9 || seconds > 10.1)) || (tc.name != "truncated" && seconds < 19.9) {
				t.Fatalf("fixture duration: %s", raw)
			}
			t.Logf("observed MP4 tracks %s; duration %.3fs", tc.codecs, seconds)
			if tc.srt == "invalid" {
				tc.srt = filepath.Join(t.TempDir(), "malformed.srt")
				write(t, tc.srt, read(t, sub)+"3\nnot a timestamp\nText\n")
			}
			// Deliver these real files through a successful external encoder. The actual prober and parser must reject them.
			shim := fmt.Sprintf(`while [ "$#" -gt 2 ]; do
 if [ "$1" = -f ]; then case "$2" in mp4) cat '%s' > "${3#file:}";; srt) cat '%s' > "${3#file:}";; esac; fi
 shift
done`, bad, tc.srt)
			if tc.name == "missing SRT" {
				shim += "\nrm '" + filepath.Join(stage.Name(), "Feature.de.srt") + "'"
			}
			got, err := preparer(t, script(t, shim)).PrepareFile(t.Context(), source, "ja", langs, stage)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || !reflect.DeepEqual(got, Prepared{}) {
				t.Fatalf("prepared %+v, error %v; want rejection (%s)", got, err, tc.reason)
			}
			checkEmptyStage(t, stage)
			if sha256.Sum256([]byte(read(t, src))) != before {
				t.Fatal("source changed")
			}
		})
	}
	if _, err := preparer(t, executable(t, "ffmpeg")).PrepareFile(t.Context(), source, "ja", langs, stage); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestRejectsMissingRuntimeOnEitherProbe(t *testing.T) {
	src, _ := validationFixture(t)
	stage := stageRoot(t)
	for pass, name := range []string{"source", "stage"} {
		t.Run(name, func(t *testing.T) {
			counter := filepath.Join(t.TempDir(), "durations")
			probe := script(t, fmt.Sprintf(`case " $* " in *" format=duration "*)
 echo probe >> '%s'
 if [ "$(wc -l < '%s' | tr -d ' ')" = %d ]; then echo '{"format":{}}'; exit 0; fi;;
esac
exec '%s' "$@"`, counter, counter, pass+1, executable(t, "ffprobe")))
			service := NewPreparer(ffprobe.New(probe), ffmpeg.New(executable(t, "ffmpeg")))
			r, err := service.PrepareFile(t.Context(), open(t, src), "ja", library.Languages{Native: "de", Foreign: "it"}, stage)
			if err == nil || !strings.Contains(err.Error(), "duration") || !reflect.DeepEqual(r, Prepared{}) {
				t.Fatalf("missing runtime: %+v, %v", r, err)
			}
			checkEmptyStage(t, stage)
		})
	}
}
