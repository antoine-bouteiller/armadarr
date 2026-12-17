package ffprobe_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestPresentationRuntimeUsesPresentedVideoOnTheOpenFile(t *testing.T) {
	for _, container := range []string{"mkv", "mov"} {
		for _, start := range []int{0, 10} {
			t.Run(fmt.Sprintf("%s/start-%d", container, start), func(t *testing.T) {
				file := presentationFixture(t, container, start, 12, true)
				got, err := ffprobe.PresentationRuntime(t.Context(), file)
				if got != 12*time.Second || err != nil {
					t.Fatalf("PresentationRuntime = %v, %v; want 12s", got, err)
				}
			})
		}
	}
}

func TestPresentationRuntimeWithLargeMP4Offset(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "offset.mp4")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", //nolint:gosec // The test generates local media with FFmpeg from PATH.
		"-f", "lavfi", "-i", "color=size=16x16:rate=25:duration=600",
		"-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=600",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "250", "-c:a", "aac", "-metadata:s:a:0", "language=eng",
		"-output_ts_offset", "720", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate video: %v: %s", err, output)
	}
	file, err := os.Open(path) //nolint:gosec // The test created this file.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	// Video ends at 1320s; primed AAC begins at 719.936s on the same clock.
	if got, err := ffprobe.PresentationRuntime(t.Context(), file); got != 600064*time.Millisecond || err != nil {
		t.Fatalf("PresentationRuntime = %v, %v; want 10m0.064s", got, err)
	}
}

func TestPresentationRuntimeDoesNotUseTheLongerAudio(t *testing.T) {
	file := presentationFixture(t, "mkv", 10, 45, true)
	got, err := ffprobe.PresentationRuntime(t.Context(), file)
	if got != 12*time.Second || err != nil {
		t.Fatalf("PresentationRuntime = %v, %v; want 12s", got, err)
	}
}

func TestPresentationRuntimeRejectsAudioOnly(t *testing.T) {
	file := presentationFixture(t, "mkv", 0, 12, false)
	if got, err := ffprobe.PresentationRuntime(t.Context(), file); got != 0 || err == nil {
		t.Fatalf("PresentationRuntime = %v, %v; want no runtime and an error", got, err)
	}
}

func presentationFixture(t *testing.T, container string, start, audioLength int, withVideo bool) *os.File {
	t.Helper()
	executable, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "presentation."+container)
	args := []string{"-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=16000:cl=mono:d=%d", audioLength)}
	if withVideo {
		args = append(args, "-f", "lavfi", "-i", "aevalsrc=0.5*cos(2*PI*517*t):s=16000:d=12",
			"-f", "lavfi", "-i", "color=size=16x16:rate=25:duration=12", "-map", "2:v", "-map", "0:a", "-map", "1:a",
			"-metadata:s:a:0", "language=fra", "-metadata:s:a:1", "language=eng", "-c:v", "mpeg4")
	}
	args = append(args, "-c:a", "pcm_s16le", "-output_ts_offset", fmt.Sprint(start), path)
	cmd := exec.CommandContext(t.Context(), executable, args...) //nolint:gosec // The test generates local media with FFmpeg from PATH.
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate video: %v: %s", err, output)
	}
	file, err := os.Open(path) //nolint:gosec // The test created this file.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement at the same path"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(7, 0); err != nil {
		t.Fatal(err)
	}
	return file
}
