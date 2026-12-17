package qualification_test

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/vad"
)

func TestPackagedDetection(t *testing.T) {
	fixture := os.Getenv("AUTOSCAN_SPEECH_FIXTURE")
	if fixture == "" {
		t.Fatal("set AUTOSCAN_SPEECH_FIXTURE to the generated fixture directory")
	}
	data, err := os.ReadFile(filepath.Join(fixture, "known.json")) //nolint:gosec // The operator supplies the local fixture directory.
	if err != nil {
		t.Fatal(err)
	}
	var known struct {
		Speech       [][2]float64 `json:"speech"`
		SpeechStream int          `json:"speechStream"`
		SilentStream int          `json:"silentStream"`
	}
	if err := json.Unmarshal(data, &known); err != nil {
		t.Fatal(err)
	}
	if len(known.Speech) != 2 {
		t.Fatalf("expected the generated fixture's two utterances, got %v", known.Speech)
	}
	input := filepath.Join(fixture, "speech.mka")
	ffmpeg := findExecutable(t, "ffmpeg")
	helper := findExecutable(t, "armadarr-silero-vad")
	model := os.Getenv("ARMADARR_VAD_MODEL")
	if model == "" {
		t.Fatal("set ARMADARR_VAD_MODEL to the packaged ONNX model")
	}
	detector := vad.New(helper, model)
	// Trim a sample from the 16 s fixture to force a partial final frame.
	speech := decode(t, ffmpeg, input, known.SpeechStream, "atrim=end_sample=255999")
	insertOddRIFFChunk(t, speech)
	silence := decode(t, ffmpeg, input, known.SilentStream, "atrim=end_sample=8000")
	// Cut the predecessor mid-utterance with 511 samples in its final frame.
	// Start the probe just before the utterance so a leaky state or context can affect it.
	endingInSpeech := decode(t, ffmpeg, input, known.SpeechStream, "atrim=end_sample=39935")
	probe := decode(t, ffmpeg, input, known.SpeechStream, "atrim=start_sample=15872:end_sample=55001")

	batch, err := detector.Detect(t.Context(), []string{speech, silence, endingInSpeech, probe})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("known speech and silence in order", func(t *testing.T) {
		if len(batch) != 4 || len(batch[0]) != len(known.Speech) || len(batch[1]) != 0 {
			t.Fatalf("batch = %v, want two speech intervals followed by a silent window", batch)
		}
		const tolerance = 300 * time.Millisecond
		for i, interval := range known.Speech {
			for j, seconds := range interval {
				want := time.Duration(seconds * float64(time.Second))
				if (batch[0][i][j] - want).Abs() > tolerance {
					t.Errorf("interval %d endpoint %d: got %s, want %s ± %s", i, j, batch[0][i][j], want, tolerance)
				}
			}
		}
		t.Logf("detected speech %v; fixture intervals %v seconds", batch[0], known.Speech)
	})
	t.Run("reset after speech at EOF", func(t *testing.T) {
		const decodedEnd = 2495937500 * time.Nanosecond
		if len(batch) != 4 || len(batch[2]) != 1 || batch[2][0][1] != decodedEnd {
			t.Fatalf("batch = %v, want a preceding window ending in speech at %s", batch, decodedEnd)
		}
		alone, err := detector.Detect(t.Context(), []string{probe})
		if err != nil {
			t.Fatal(err)
		}
		if len(alone) != 1 || len(alone[0]) == 0 || !slices.Equal(batch[3], alone[0]) {
			t.Errorf("speech after a speech-ending window = %v, alone = %v; want identical nonempty intervals", batch[3], alone)
		}
	})

	t.Run("unavailable model fails without speech", func(t *testing.T) {
		missing := vad.New(helper, filepath.Join(t.TempDir(), "missing.onnx"))
		result, err := missing.Detect(t.Context(), []string{speech})
		if err == nil || result != nil {
			t.Errorf("Detect = %v, %v; want nil intervals and an error", result, err)
		}
	})
}

func findExecutable(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func decode(t *testing.T, ffmpeg, input string, stream int, trim string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "window.wav")
	//nolint:gosec // ffmpeg is resolved from PATH for this local fixture test.
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file",
		"-i", input, "-map", "0:"+strconv.Itoa(stream), "-af", trim, "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("decode fixture: %v: %s", err, out)
	}
	return path
}

func insertOddRIFFChunk(t *testing.T, path string) {
	t.Helper()
	wav, err := os.ReadFile(path) //nolint:gosec // The path comes from the test's private decode directory.
	if err != nil {
		t.Fatal(err)
	}
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatal("ffmpeg did not produce a RIFF WAV")
	}
	const chunk = "JUNK\x03\x00\x00\x00xyz\x00"
	withChunk := append(append(append([]byte{}, wav[:12]...), chunk...), wav[12:]...)
	binary.LittleEndian.PutUint32(withChunk[4:8], binary.LittleEndian.Uint32(wav[4:8])+uint32(len(chunk)))
	if err := os.WriteFile(path, withChunk, 0o600); err != nil { //nolint:gosec // Only the test's decoded copy is modified.
		t.Fatal(err)
	}
}
