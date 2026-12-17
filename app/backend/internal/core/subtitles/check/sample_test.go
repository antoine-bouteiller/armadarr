package check_test

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

func TestSampleBatchesOrderedDisjointWindowsFromTheOriginalTrack(t *testing.T) {
	video := sampleFixture(t, "12")
	// Probing runtime and decoding must use the same unlinked generation,
	// regardless of where the previous invocation left its descriptor.
	runtime, err := ffprobe.PresentationRuntime(t.Context(), video.File)
	if err != nil || runtime != 12*time.Second {
		t.Fatalf("PresentationRuntime = %v, %v; want 12s", runtime, err)
	}
	starts := []time.Duration{720, 2160, 3600, 5040, 6480, 7920, 9360, 10800}
	firstSamples := []int{328, 983, 1311, 1966, 2294, 2621, 3277, 3604}
	var paths []string
	detector := detectFunc(func(_ context.Context, files []string) ([][][2]time.Duration, error) {
		if paths != nil || len(files) != len(starts) {
			t.Fatalf("unexpected detector batch: %v after %v", files, paths)
		}
		paths = append([]string(nil), files...)
		for ordinal, path := range files {
			pcm := readSamples(t, path)
			want := 23040 // 1.44 seconds, clipped at the next start.
			if ordinal == 7 {
				want = 19200 // 1.2 seconds, clipped at the video end.
			}
			if len(pcm) != 2*want {
				t.Fatalf("WAV %d has %d samples, want %d", ordinal, len(pcm)/2, want)
			}
			first := int(binary.LittleEndian.Uint16(pcm))
			if delta := first - firstSamples[ordinal]; delta < -1 || delta > 1 {
				t.Fatalf("WAV %d first sample = %d, want %d (±1)", ordinal, first, firstSamples[ordinal])
			}
		}
		result := make([][][2]time.Duration, len(files))
		result[0] = [][2]time.Duration{{100 * time.Millisecond, 200 * time.Millisecond}}
		result[7] = [][2]time.Duration{{77 * time.Millisecond, 204 * time.Millisecond}}
		return result, nil
	})
	got, err := check.Sample(t.Context(), video, runtime, detector)
	if err != nil || len(got.Windows) != 8 || len(paths) != 8 {
		t.Fatalf("Sample = %+v, %v, batch size %d; want 8 usable windows in one batch", got, err, len(paths))
	}
	for ordinal, window := range got.Windows {
		length := 1440 * time.Millisecond
		if ordinal == 7 {
			length = 1200 * time.Millisecond
		}
		if window.Start != starts[ordinal]*time.Millisecond || window.Length != length {
			t.Fatalf("window %d = %+v, want start=%dms length=%v", ordinal, window, starts[ordinal], length)
		}
	}
	first, last := got.Windows[0].Speech, got.Windows[7].Speech
	if !reflect.DeepEqual(first, [][2]time.Duration{{820 * time.Millisecond, 920 * time.Millisecond}}) ||
		!reflect.DeepEqual(last, [][2]time.Duration{{10877 * time.Millisecond, 11004 * time.Millisecond}}) {
		t.Fatalf("first and last speech = %v, %v, want [820ms,920ms) and [10.877s,11.004s)", first, last)
	}
	assertScratchRemoved(t, paths)
}

func TestSampleDoesNotDecodeWithoutOneMatchingAudioStream(t *testing.T) {
	for _, test := range []struct {
		name   string
		tracks []ffprobe.Track
	}{
		{"no matching tag", []ffprobe.Track{{Kind: "audio", Language: "fra"}, {Kind: "audio", Language: "und"}}},
		{"two normalized matches", []ffprobe.Track{{Kind: "audio", Index: 1, Language: "eng"}, {Kind: "audio", Index: 2, Language: "en-US"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// No descriptor is available, so any attempt to decode is an error.
			video := check.Video{Snapshot: &ffprobe.Snapshot{Tracks: test.tracks}, OriginalLanguage: "en"}
			got, err := check.Sample(t.Context(), video, 12*time.Second, nil)
			if err != nil || got.Windows != nil {
				t.Fatalf("Sample = %+v, %v, want nil windows and no error", got, err)
			}
		})
	}
}

func TestSampleRequiresDetectorBeforeDecodingMatchingAudio(t *testing.T) {
	// A matching stream needs timing, but there is no descriptor to decode.
	video := check.Video{
		Snapshot:         &ffprobe.Snapshot{Tracks: []ffprobe.Track{{Kind: "audio", Language: "eng"}}},
		OriginalLanguage: "en",
	}
	got, err := check.Sample(t.Context(), video, 12*time.Second, nil)
	if got.Windows != nil || !errors.Is(err, check.ErrDetectorUnavailable) {
		t.Fatalf("Sample = %+v, %v; want no windows and ErrDetectorUnavailable", got, err)
	}
}

func TestSampleWithNoDecodedCoverageDoesNotCallDetector(t *testing.T) {
	// Both streams exist, but the uniquely matched audio ends before 0.72 s.
	got, err := check.Sample(t.Context(), sampleFixture(t, "0.5"), 12*time.Second, unexpectedDetector(t))
	if err != nil || got.Windows == nil || len(got.Windows) != 0 {
		t.Fatalf("Sample = %+v, %v, want empty non-nil windows and no error", got, err)
	}
}

func TestSampleDiscardsTheBatchAndCleansScratchOnDetectorFailure(t *testing.T) {
	detectorErr := errors.New("detector failure")
	for _, test := range []struct {
		name string
		want error
	}{
		{"failure", detectorErr},
		{"canceled during detector call", context.Canceled},
		{"wrong result count", nil},
		{"unsorted intervals", nil},
		{"overlapping intervals", nil},
		{"out of bounds interval", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var paths []string
			detector := detectFunc(func(_ context.Context, files []string) ([][][2]time.Duration, error) {
				paths = append([]string(nil), files...)
				result := make([][][2]time.Duration, len(files))
				result[0] = [][2]time.Duration{{0, 100 * time.Millisecond}}
				switch test.name {
				case "failure":
					return result, detectorErr
				case "canceled during detector call":
					cancel()
				case "wrong result count":
					return result[:len(result)-1], nil
				case "unsorted intervals":
					result[len(result)-1] = [][2]time.Duration{{200 * time.Millisecond, 300 * time.Millisecond}, {0, 100 * time.Millisecond}}
				case "overlapping intervals":
					result[len(result)-1] = [][2]time.Duration{{0, 200 * time.Millisecond}, {100 * time.Millisecond, 300 * time.Millisecond}}
				case "out of bounds interval":
					result[len(result)-1] = [][2]time.Duration{{0, 1201 * time.Millisecond}}
				}
				return result, nil
			})
			got, err := check.Sample(ctx, sampleFixture(t, "12"), 12*time.Second, detector)
			if len(paths) == 0 || got.Windows != nil || err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("Sample = %+v, %v after %d WAVs; want a detector batch, no speech and an error (cause %v)", got, err, len(paths), test.want)
			}
			assertScratchRemoved(t, paths)
		})
	}
}

func unexpectedDetector(t *testing.T) check.VAD {
	t.Helper()
	return detectFunc(func(context.Context, []string) ([][][2]time.Duration, error) {
		t.Fatal("detector must not be called")
		return nil, nil
	})
}

type detectFunc func(context.Context, []string) ([][][2]time.Duration, error)

func (detect detectFunc) Detect(ctx context.Context, paths []string) ([][][2]time.Duration, error) {
	return detect(ctx, paths)
}

func sampleFixture(t *testing.T, audioLength string) check.Video {
	t.Helper()
	executable, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	probePath, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "clip.mkv")
	cmd := exec.CommandContext(t.Context(), executable, "-v", "error", //nolint:gosec // The test generates local media with FFmpeg from PATH.
		"-f", "lavfi", "-i", "color=size=16x16:rate=25:duration=12",
		"-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=12",
		"-f", "lavfi", "-i", fmt.Sprintf("aevalsrc=0.01*(floor(t)+1):s=16000:d=%s", audioLength),
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-metadata:s:a:0", "language=fra", "-metadata:s:a:1", "language=eng",
		"-output_ts_offset", "10", "-c:v", "mpeg4", "-c:a", "pcm_s16le", path)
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
	snapshot, err := ffprobe.New(probePath).Probe(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	return check.Video{File: file, Snapshot: &snapshot, OriginalLanguage: "en"}
}

func readSamples(t *testing.T, path string) []byte {
	t.Helper()
	wav, err := os.ReadFile(path) //nolint:gosec // The detector reads scratch files written by Sample.
	if err != nil {
		t.Fatal(err)
	}
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || int64(binary.LittleEndian.Uint32(wav[4:8])) != int64(len(wav)-8) {
		t.Fatal("detector input is not RIFF WAVE")
	}
	validFormat := false
	for chunks := wav[12:]; len(chunks) >= 8; {
		size := int(binary.LittleEndian.Uint32(chunks[4:8]))
		if len(chunks)-8 < size || len(chunks)-8 < size+size%2 {
			t.Fatal("malformed WAV chunk")
		}
		body := chunks[8 : 8+size]
		switch string(chunks[:4]) {
		case "fmt ":
			validFormat = size >= 16 && binary.LittleEndian.Uint32(body[0:4]) == 0x00010001 &&
				binary.LittleEndian.Uint32(body[4:8]) == 16000 && binary.LittleEndian.Uint16(body[14:16]) == 16
		case "data":
			if !validFormat {
				t.Fatal("detector input is not 16 kHz mono PCM16")
			}
			return body
		}
		chunks = chunks[8+size+size%2:]
	}
	t.Fatal("no WAV data chunk")
	return nil
}

func assertScratchRemoved(t *testing.T, paths []string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("scratch %q: %v, want removed", path, err)
		}
	}
}
