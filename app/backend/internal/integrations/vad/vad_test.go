package vad_test

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/vad"
)

func TestDetectBatch(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("VAD_TEST_CALLS", calls)
	helper := writeHelper(t, `printf '%s\n' "$@" >> "$VAD_TEST_CALLS"
printf '%s\n' '[[[0, 3]], [], [[2, 4], [4, 8]]]'
`)
	model := filepath.Join(t.TempDir(), "model with spaces.onnx")
	paths := []string{writeWAV(t, "speech.wav"), writeWAV(t, "silence.wav"), writeWAV(t, "last speech.wav")}
	got, err := vad.New(helper, model).Detect(t.Context(), paths)
	if err != nil {
		t.Fatal(err)
	}
	want := [][][2]time.Duration{{{0, 187500}}, {}, {{125000, 250000}, {250000, 500000}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Detect = %v, want %v", got, want)
	}
	args, err := os.ReadFile(calls) //nolint:gosec // This trace is in the test's private directory.
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := strings.Join(append([]string{"--model", model, "--"}, paths...), "\n") + "\n"
	if string(args) != wantArgs {
		t.Errorf("helper arguments = %q, want one call with %q", args, wantArgs)
	}
}

func TestDetectRejectsInvalidResponse(t *testing.T) {
	paths := []string{writeWAV(t, "first.wav"), writeWAV(t, "second.wav")}
	for _, tc := range []struct{ name, reply string }{
		{"malformed JSON", `[[[0, 2]],`},
		{"trailing JSON", `[[[0, 2]], []] []`},
		{"wrong list count", `[[[0, 2]]]`},
		{"null window", `[[[0, 2]], null]`},
		{"null start", `[[[0, 2]], [[null, 2]]]`},
		{"fractional sample", `[[[0, 2]], [[0, 2.5]]]`},
		{"too many endpoints", `[[[0, 2]], [[0, 1, 2]]]`},
		{"unsorted", `[[[0, 2]], [[5, 6], [1, 3]]]`},
		{"overlapping", `[[[0, 2]], [[1, 5], [3, 7]]]`},
		{"negative start", `[[[0, 2]], [[-1, 1]]]`},
		{"past decoded end", `[[[0, 2]], [[1, 9]]]`},
		{"empty interval", `[[[0, 2]], [[2, 2]]]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper := writeHelper(t, "printf '%s\\n' '"+tc.reply+"'\n")
			got, err := vad.New(helper, "model.onnx").Detect(t.Context(), paths)
			if err == nil || got != nil {
				t.Errorf("Detect = %v, %v; want nil intervals and an error", got, err)
			}
		})
	}
}

func TestDetectProcessFailure(t *testing.T) {
	paths := []string{writeWAV(t, "speech.wav")}
	t.Run("unavailable executable", func(t *testing.T) {
		got, err := vad.New(filepath.Join(t.TempDir(), "missing-helper"), "model.onnx").Detect(t.Context(), paths)
		if err == nil || got != nil {
			t.Errorf("Detect = %v, %v; want nil intervals and an error", got, err)
		}
	})
	t.Run("missing model configuration", func(t *testing.T) {
		helper := writeHelper(t, "echo '[[]]'\n")
		got, err := vad.New(helper, "").Detect(t.Context(), paths)
		if err == nil || got != nil {
			t.Errorf("Detect = %v, %v; want nil intervals and an error", got, err)
		}
	})
	t.Run("nonzero exit with valid stdout", func(t *testing.T) {
		helper := writeHelper(t, "echo '[[[0, 2]]]'\necho 'model could not be read' >&2\nexit 1\n")
		got, err := vad.New(helper, "model.onnx").Detect(t.Context(), paths)
		if err == nil || got != nil || !strings.Contains(err.Error(), "model could not be read") {
			t.Errorf("Detect = %v, %v; want no intervals and the helper diagnostic", got, err)
		}
	})
	t.Run("canceled subprocess", func(t *testing.T) {
		helper := writeHelper(t, "exec sleep 30\n")
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		got, err := vad.New(helper, "model.onnx").Detect(ctx, paths)
		if !errors.Is(err, context.DeadlineExceeded) || got != nil {
			t.Errorf("Detect = %v, %v; want nil intervals and deadline exceeded", got, err)
		}
	})
}

func writeHelper(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "armadarr-silero-vad")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+script), 0o700); err != nil { //nolint:gosec // The private test helper needs owner execute permission.
		t.Fatal(err)
	}
	return path
}

func writeWAV(t *testing.T, name string) string {
	t.Helper()
	// Eight PCM samples in a mono 16 kHz WAV.
	wave := make([]byte, 60)
	copy(wave, "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	binary.LittleEndian.PutUint32(wave[4:], 52)
	binary.LittleEndian.PutUint32(wave[24:], 16000)
	binary.LittleEndian.PutUint32(wave[28:], 32000)
	binary.LittleEndian.PutUint16(wave[32:], 2)
	binary.LittleEndian.PutUint16(wave[34:], 16)
	copy(wave[36:], "data\x10\x00\x00\x00")
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, wave, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
