package transcoding

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestPreparesAbsoluteStreamIndicesAcrossDroppedDataTrack(t *testing.T) {
	main := mainFixture(t)
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	write(t, data, "metadata")
	ts := filepath.Join(dir, "data.ts")
	encode(t, "-i", main, "-f", "data", "-i", data, "-map", "0:v:0", "-map", "1", "-c", "copy", "-f", "mpegts", ts)
	src := filepath.Join(dir, "with-data.mp4")
	encode(t, "-i", main, "-i", ts,
		"-map", "0:v:0",
		"-map", "1:d",
		"-map", "0:a:0",
		"-map", "0:a:2",
		"-map", "0:a:3",
		"-map", "0:a:4",
		"-map", "0:s", "-c", "copy", "-tag:d", "gpmd",
		"-c:s", "mov_text",
		"-metadata:s:a:1", "language=deu", src)
	dataTrack := run(t, "ffprobe", "-v", "error", "-select_streams", "d", "-show_entries", "stream=index", "-of", "csv=p=0", src)
	if strings.TrimSpace(dataTrack) != "1" {
		t.Fatalf("data fixture: %q", dataTrack)
	}
	service := preparer(t, executable(t, "ffmpeg"))
	stage := stageRoot(t)
	opened := open(t, src)
	if err := os.Rename(src, src+".old"); err != nil {
		t.Fatal(err)
	}
	write(t, src, "path replaced after confined open")
	result, err := service.PrepareFile(t.Context(), opened, "ja", library.Languages{Native: "de", Foreign: "it"}, stage)
	if err != nil {
		t.Fatal(err)
	}
	checkTracks(t, result.Snapshot, "video/h264/und", "audio/aac/jpn", "audio/ac3/ger", "audio/aac/ita")
	if len(result.Sidecars) != 1 || !strings.Contains(read(t, filepath.Join(stage.Name(), result.Sidecars[0].Path)), "Buongiorno!") {
		t.Fatal(result.Sidecars)
	}
}

func TestNativeConformingMP4NeverStartsEncoderAndMatroskaNamedMP4IsRewritten(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "native.mp4")
	encode(t,
		"-f", "lavfi", "-i", "color=size=32x32:rate=2:duration=4",
		"-f", "lavfi", "-i", "sine=duration=4",
		"-c:v", "libx264",
		"-c:a", "aac",
		"-metadata:s:a:0", "language=ger", src)
	service := preparer(t, filepath.Join(dir, "no-encoder"))
	stage := stageRoot(t)
	langs := library.Languages{Native: "de", Foreign: "it"}
	result, err := service.PrepareFile(t.Context(), open(t, src), "deu", langs, stage)
	if err != nil || result.StagedMP4 != "" || len(result.Sidecars) != 0 {
		t.Fatalf("conforming: %+v %v", result, err)
	}
	checkTracks(t, result.Snapshot, "video/h264/und", "audio/aac/ger")
	checkEmptyStage(t, stage)
	misnamed := filepath.Join(dir, "actually-matroska.mp4")
	encode(t, "-i", src, "-c", "copy", "-f", "matroska", misnamed)
	service = preparer(t, executable(t, "ffmpeg"))
	result, err = service.PrepareFile(t.Context(), open(t, misnamed), "de", langs, stage)
	if err != nil || result.StagedMP4 == "" || result.Snapshot.Container != mp4Container {
		t.Fatalf("misnamed: %+v %v", result, err)
	}
	forced := filepath.Join(dir, "de.srt")
	full := filepath.Join(dir, "it.srt")
	write(t, forced, "1\n00:00:00,100 --> 00:00:03,000\nDeutsch\n\n")
	write(t, full, "1\n00:00:00,100 --> 00:00:03,000\nItaliano\n\n")
	mkv := filepath.Join(dir, "both.mkv")
	encode(t, "-i", src, "-i", full, "-i", forced,
		"-map", "0",
		"-map", "1",
		"-map", "2", "-c", "copy",
		"-metadata:s:s:0", "language=ita",
		"-metadata:s:s:1", "language=deu",
		"-disposition:s:1", "forced", mkv)
	result, err = service.PrepareFile(t.Context(), open(t, mkv), "de", langs, stage)
	if err != nil {
		t.Fatal(err)
	}
	want := []Sidecar{{Path: "both.de.forced.srt", Language: "de", Forced: true}}
	if !reflect.DeepEqual(result.Sidecars, want) || !strings.Contains(read(t, filepath.Join(stage.Name(), want[0].Path)), "Deutsch") {
		t.Fatalf("native sidecars: %+v", result.Sidecars)
	}
}

func TestDuplicateLanguagesPreferNonSDHAndUnlabelledAAC(t *testing.T) {
	dir := t.TempDir()
	sdh, full := filepath.Join(dir, "sdh.srt"), filepath.Join(dir, "full.srt")
	write(t, sdh, "1\n00:00:01,000 --> 00:00:03,500\n[MUSIC]\n\n")
	write(t, full, "1\n00:00:01,000 --> 00:00:03,500\nHallo\n\n")
	src := filepath.Join(dir, "dub.mkv")
	encode(t,
		"-f", "lavfi", "-i", "color=size=32x32:rate=2:duration=4",
		"-f", "lavfi", "-i", "sine=sample_rate=48000:duration=4", "-i", sdh, "-i", full,
		"-map", "0",
		"-map", "1",
		"-map", "1",
		"-map", "1",
		"-map", "2",
		"-map", "3",
		"-c:v", "libx264", "-c:a:0", "dca", "-strict", "-2", "-c:a:1", "aac", "-c:a:2", "ac3",
		"-c:s", "srt",
		"-metadata:s:a:0", "language=jpn",
		"-metadata:s:a:2", "language=ger",
		"-metadata:s:s:0", "title=German SDH",
		"-metadata:s:s:0", "language=de",
		"-metadata:s:s:1", "language=ger", src)
	stage := stageRoot(t)
	result, err := preparer(t, executable(t, "ffmpeg")).PrepareFile(t.Context(), open(t, src), "ja", library.Languages{Native: "de", Foreign: "de"}, stage)
	if err != nil {
		t.Fatal(err)
	}
	checkTracks(t, result.Snapshot, "video/h264/und", "audio/aac/jpn", "audio/ac3/ger")
	in := packetHashes(t, src, "a:1")
	out := packetHashes(t, filepath.Join(stage.Name(), result.StagedMP4), "a:0")
	if len(in) == 0 || !reflect.DeepEqual(in, out) {
		t.Fatal("unlabelled AAC payloads were not copied")
	}
	tagged := filepath.Join(dir, "tagged.mkv")
	encode(t, "-i", src, "-map", "0:v", "-map", "0:a:1", "-map", "0:a:2", "-map", "0:s", "-c", "copy", "-metadata:s:a:0", "language=jpn", tagged)
	result, err = preparer(t, executable(t, "ffmpeg")).PrepareFile(t.Context(), open(t, tagged), "ja", library.Languages{Native: "de", Foreign: "de"}, stage)
	if err != nil {
		t.Fatal(err)
	}
	checkTracks(t, result.Snapshot, "video/h264/und", "audio/aac/jpn", "audio/ac3/ger")
	if len(result.Sidecars) != 1 || result.Sidecars[0] != (Sidecar{Path: "tagged.de.srt", Language: "de"}) || !strings.Contains(read(t, filepath.Join(stage.Name(), result.Sidecars[0].Path)), "Hallo") {
		t.Fatal(result.Sidecars)
	}
}

func TestExtractedCueDensityAndScreenTimeNameTheSidecar(t *testing.T) {
	for _, tc := range []struct{ duration, end, suffix string }{{"20.25", "05,000", ".forced.srt"}, {"20", "04,000", ".srt"}, {"20", "03,999", ".forced.srt"}} {
		t.Run(tc.duration+"_"+tc.end, func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "sparse.mp4")
			sub := filepath.Join(dir, "cue.srt")
			write(t, sub, fmt.Sprintf("1\n00:00:01,000 --> 00:00:%s\nHallo\n\n", tc.end))
			encode(t,
				"-f", "lavfi", "-i", "color=size=16x16:rate=4:duration="+tc.duration,
				"-f", "lavfi", "-i", "sine=duration="+tc.duration, "-i", sub,
				"-map", "0",
				"-map", "1",
				"-map", "2",
				"-c:v", "libx264",
				"-c:a", "aac",
				"-c:s", "mov_text",
				"-metadata:s:a:0", "language=jpn",
				"-metadata:s:s:0", "language=ger", src)
			stage := stageRoot(t)
			result, err := preparer(t, executable(t, "ffmpeg")).PrepareFile(t.Context(), open(t, src), "ja", library.Languages{Native: "de", Foreign: "de"}, stage)
			if err != nil {
				t.Fatal(err)
			}
			want := "sparse.de" + tc.suffix
			if len(result.Sidecars) != 1 || result.Sidecars[0].Path != want || result.Sidecars[0].Forced != (tc.suffix == ".forced.srt") {
				t.Fatalf("sidecars = %+v, want %s", result.Sidecars, want)
			}
			if _, err := stage.Stat(want); err != nil {
				t.Fatal(err)
			}
		})
	}
}
