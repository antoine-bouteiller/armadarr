package ffmpeg_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
)

func TestAudioWindowUsesDecodedPresentationCoverage(t *testing.T) {
	executable, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int{0, 10} {
		t.Run(fmt.Sprintf("start-%d", offset), func(t *testing.T) {
			file := gapFixture(t, executable, offset)
			// A continuous decode is an independent reference for each source
			// sample. Its raw output joins the two 2-second runs without gaps.
			cmd := exec.CommandContext(t.Context(), executable, "-v", "error", "-protocol_whitelist", "fd", "-i", "fd:", //nolint:gosec // Local fixture with a PATH-resolved FFmpeg.
				"-map", "0:2", "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
			cmd.Stdin = file
			full, err := cmd.Output()
			if err != nil || len(full) != 128000 {
				t.Fatalf("continuous decode: %d bytes, %v; want 128000 bytes", len(full), err)
			}
			// Never reopen the observed pathname or rely on its current offset.
			if err := os.Remove(file.Name()); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file.Name(), []byte("replacement"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, crop := range []struct {
				name       string
				start, end time.Duration
				want       []byte
			}{
				{"verified leading gap", 2 * time.Second, 5 * time.Second, append(make([]byte, 64000, 96000), full[:32000]...)},
				{"verified internal gap", 5 * time.Second, 9500 * time.Millisecond, bytes.Join([][]byte{full[32000:64000], make([]byte, 64000), full[64000:112000]}, nil)},
				{"gap without source frames", 7 * time.Second, 7500 * time.Millisecond, nil},
				{"past audio EOF", 10 * time.Second, 11 * time.Second, nil},
				{"unfilled EOF tail", 9500 * time.Millisecond, 11 * time.Second, full[112000:]},
				{"start inside a packet", 4520 * time.Millisecond, 4720 * time.Millisecond, full[16640:23040]},
			} {
				t.Run(crop.name, func(t *testing.T) {
					got, err := ffmpeg.AudioWindow(t.Context(), file, 2, crop.start, crop.end)
					if err != nil {
						t.Fatal(err)
					}
					// Only the internal gap crop seeks and may lack proof of coverage.
					if len(got) == 0 && crop.name == "verified internal gap" {
						t.Log("window excluded because coverage could not be established")
						return
					}
					if !bytes.Equal(got, crop.want) {
						prefix := bytes.Equal(got[:min(len(got), 1792)], crop.want[:min(len(crop.want), 1792)])
						t.Fatalf("got %d samples, want %d; first 896 samples match: %v", len(got)/2, len(crop.want)/2, prefix)
					}
					t.Logf("verified %d exact PCM samples", len(got)/2)
				})
			}
		})
	}
}

func TestAudioWindowToleratesMillisecondTimestampRounding(t *testing.T) {
	executable, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, quantum := range []struct {
		name    string
		samples int
		want    int
	}{
		// Remuxes from Matroska round 1024-sample AAC frames to whole milliseconds.
		{"1 ms", 48, 64000},
		{"10 ms", 480, 0},
	} {
		t.Run(quantum.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rounded.mp4")
			cmd := exec.CommandContext(t.Context(), executable, "-v", "error", //nolint:gosec // The test generates local media with FFmpeg from PATH.
				"-f", "lavfi", "-i", "aevalsrc=0.5*sin(2*PI*440*t):s=48000:d=6", "-c:a", "aac",
				"-bsf:a", fmt.Sprintf("setts=ts=round(TS/%d)*%d", quantum.samples, quantum.samples), path)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("generate audio: %v: %s", err, output)
			}
			file, err := os.Open(path) //nolint:gosec // The test created this file.
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			got, err := ffmpeg.AudioWindow(t.Context(), file, 0, 2*time.Second, 4*time.Second)
			if err != nil || len(got) != quantum.want {
				t.Fatalf("got %d bytes, %v; want %d bytes", len(got), err, quantum.want)
			}
		})
	}
}

func gapFixture(t *testing.T, executable string, offset int) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gaps.mkv")
	cmd := exec.CommandContext(t.Context(), executable, "-v", "error", //nolint:gosec // The test generates local media with FFmpeg from PATH.
		"-f", "lavfi", "-i", "color=size=16x16:rate=25:duration=12",
		"-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=12",
		"-f", "lavfi", "-i", "aevalsrc=0.5*cos(2*PI*517*t):s=16000:n=1024:d=2",
		"-f", "lavfi", "-i", "aevalsrc=0.5*cos(2*PI*331*t):s=16000:n=1024:d=2",
		"-filter_complex", `[2:a][3:a]concat=n=2:v=0:a=1,asetpts=PTS+if(gte(T\,2)\,6/TB\,4/TB)[original]`,
		"-map", "0:v", "-map", "1:a", "-map", "[original]", "-metadata:s:a:0", "language=fra", "-metadata:s:a:1", "language=eng",
		"-output_ts_offset", fmt.Sprint(offset), "-c:v", "mpeg4", "-c:a", "pcm_s16le", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate video: %v: %s", err, output)
	}
	file, err := os.Open(path) //nolint:gosec // The test created this file.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}
