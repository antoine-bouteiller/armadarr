// Package vad runs the standalone Silero speech detector on decoded WAV windows.
package vad

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const sampleDuration = time.Second / 16000

// Detector invokes one fixed helper with one local Silero model.
type Detector struct{ executable, model string }

// New takes the helper executable and model path resolved by the caller.
func New(executable, model string) *Detector {
	return &Detector{executable: executable, model: model}
}

// Detect invokes the helper once for an ordered batch of 16 kHz mono PCM WAVs.
// Intervals are half-open, relative to each WAV. An error yields no intervals.
func (d *Detector) Detect(ctx context.Context, wavPaths []string) ([][][2]time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(wavPaths) == 0 {
		return [][][2]time.Duration{}, nil
	}
	if d.model == "" {
		return nil, errors.New("missing Silero VAD model path")
	}
	args := append([]string{"--model", d.model, "--"}, wavPaths...)
	cmd := exec.CommandContext(ctx, d.executable, args...) //nolint:gosec // The caller resolves the executable; WAV paths are positional arguments.
	output, err := cmd.Output()
	if err != nil {
		var failure *exec.ExitError
		if errors.As(err, &failure) && len(failure.Stderr) != 0 {
			return nil, fmt.Errorf("run Silero VAD: %w: %s", cmp.Or(ctx.Err(), err), failure.Stderr)
		}
		return nil, fmt.Errorf("run Silero VAD: %w", cmp.Or(ctx.Err(), err))
	}
	var samples [][][]*int64
	if err := json.Unmarshal(output, &samples); err != nil {
		return nil, fmt.Errorf("decode Silero VAD response: %w", err)
	}
	if samples == nil || len(samples) != len(wavPaths) {
		return nil, fmt.Errorf("invalid Silero VAD list count: got %d, want %d", len(samples), len(wavPaths))
	}
	result := make([][][2]time.Duration, len(samples))
	for i, window := range samples {
		if window == nil {
			return nil, fmt.Errorf("expected Silero VAD interval list for window %d", i)
		}
		count, err := wavSampleCount(wavPaths[i])
		if err != nil {
			return nil, fmt.Errorf("read Silero VAD window %d length: %w", i, err)
		}
		result[i] = make([][2]time.Duration, len(window))
		var previousEnd int64
		for index, interval := range window {
			if len(interval) != 2 || interval[0] == nil || interval[1] == nil {
				return nil, fmt.Errorf("expected two integer samples for Silero VAD window %d interval %d", i, index)
			}
			start, end := *interval[0], *interval[1]
			if start < previousEnd || end <= start || end > count {
				return nil, fmt.Errorf("invalid bounds [%d, %d) for Silero VAD window %d interval %d (%d decoded samples)", start, end, i, index, count)
			}
			result[i][index] = [2]time.Duration{time.Duration(start) * sampleDuration, time.Duration(end) * sampleDuration}
			previousEnd = end
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// The native helper validates the audio format. Independently obtain the sample
// count from the PCM chunk so an out-of-bounds response cannot pass validation.
func wavSampleCount(path string) (int64, error) {
	file, err := os.Open(path) //nolint:gosec // The caller supplies the decoded scratch WAVs.
	if err != nil {
		return 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	var header [12]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return 0, err
	}
	limit := int64(binary.LittleEndian.Uint32(header[4:8])) + 8
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" || limit > info.Size() {
		return 0, errors.New("invalid RIFF/WAVE header")
	}
	var chunk [8]byte
	for offset := int64(len(header)); offset+8 <= limit; {
		if _, err := file.ReadAt(chunk[:], offset); err != nil {
			return 0, err
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		offset += 8 + size + size%2
		if offset > limit {
			return 0, errors.New("truncated WAV chunk")
		}
		if string(chunk[:4]) == "data" {
			if size%2 != 0 {
				return 0, errors.New("incomplete PCM sample")
			}
			return size / 2, nil
		}
	}
	return 0, errors.New("missing WAV data chunk")
}
