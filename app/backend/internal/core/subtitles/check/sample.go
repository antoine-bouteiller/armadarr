package check

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

// Video identifies the already validated video generation to sample. Do not
// use File concurrently while sampling or probing.
type Video struct {
	File             *os.File
	Snapshot         *ffprobe.Snapshot
	OriginalLanguage string
}

// VAD detects speech intervals relative to sample zero in each input WAV.
type VAD interface {
	Detect(ctx context.Context, wavPaths []string) ([][][2]time.Duration, error)
}

// ErrDetectorUnavailable means the original audio requires timing but no detector was supplied.
var ErrDetectorUnavailable = errors.New("no speech detector")

// Sample decodes disjoint windows of the unique original-language audio
// stream, then submits the usable WAVs to the detector in one ordered batch.
func Sample(ctx context.Context, video Video, runtime time.Duration, vad VAD) (speech Speech, sampleErr error) {
	if err := ctx.Err(); err != nil {
		return Speech{}, err
	}
	if runtime <= 0 {
		return Speech{}, errors.New("unknown video runtime")
	}
	index, unique := originalAudio(video)
	if !unique {
		return Speech{}, nil
	}
	if vad == nil {
		return Speech{}, ErrDetectorUnavailable
	}

	var scratch string
	defer func() {
		if scratch != "" {
			if err := os.RemoveAll(scratch); err != nil {
				speech = Speech{}
				sampleErr = errors.Join(sampleErr, fmt.Errorf("remove speech samples: %w", err))
			}
		}
	}()
	paths := make([]string, 0, WindowCount)
	windows := make([]Window, 0, WindowCount)
	for ordinal := range WindowCount {
		start := windowStart(runtime, ordinal)
		end := runtime
		if ordinal < WindowCount-1 {
			end = windowStart(runtime, ordinal+1)
		}
		if start >= end {
			continue
		}
		end = start + min(WindowLength, end-start)
		pcm, err := ffmpeg.AudioWindow(ctx, video.File, index, start, end)
		if err != nil {
			return Speech{}, fmt.Errorf("decode speech window %d: %w", ordinal, err)
		}
		if len(pcm) == 0 {
			continue
		}
		if scratch == "" {
			scratch, err = os.MkdirTemp("", "armadarr-speech-")
			if err != nil {
				return Speech{}, err
			}
		}
		path := filepath.Join(scratch, strconv.Itoa(ordinal)+".wav")
		if err := writeSampleWAV(path, pcm); err != nil {
			return Speech{}, err
		}
		paths = append(paths, path)
		windows = append(windows, Window{Start: start, Length: time.Duration(len(pcm)/2) * (time.Second / ffmpeg.SpeechSampleRate)})
	}
	if err := ctx.Err(); err != nil {
		return Speech{}, err
	}
	if len(paths) == 0 {
		return Speech{Windows: windows}, nil
	}
	intervals, err := vad.Detect(ctx, paths)
	if cause := ctx.Err(); cause != nil {
		return Speech{}, cause
	}
	if err != nil {
		return Speech{}, fmt.Errorf("detect speech: %w", err)
	}
	if len(intervals) != len(windows) {
		return Speech{}, fmt.Errorf("detector returned %d interval lists for %d windows", len(intervals), len(windows))
	}
	for ordinal, window := range windows {
		var previousEnd time.Duration
		for _, interval := range intervals[ordinal] {
			start, end := interval[0], interval[1]
			if start < previousEnd || start >= end || end > window.Length {
				return Speech{}, fmt.Errorf("invalid detector interval %v in window %d", interval, ordinal)
			}
			windows[ordinal].Speech = append(windows[ordinal].Speech, [2]time.Duration{window.Start + start, window.Start + end})
			previousEnd = end
		}
	}
	if err := ctx.Err(); err != nil {
		return Speech{}, err
	}
	return Speech{Windows: windows}, nil
}

func originalAudio(video Video) (index int, unique bool) {
	language := library.NormalizeLanguage(video.OriginalLanguage)
	if language == "" || video.Snapshot == nil {
		return 0, false
	}
	for _, track := range video.Snapshot.Tracks {
		if track.Kind == "audio" && library.NormalizeLanguage(track.Language) == language {
			if unique {
				return 0, false
			}
			index, unique = track.Index, true
		}
	}
	return index, unique
}

func windowStart(runtime time.Duration, ordinal int) time.Duration {
	percent := time.Duration(6 + 12*ordinal)
	return runtime/100*percent + runtime%100*percent/100
}

func writeSampleWAV(path string, pcm []byte) error {
	wav := make([]byte, 0, 44+len(pcm))
	wav = append(wav, "RIFF"...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(36+len(pcm))) //nolint:gosec // WindowLength bounds PCM to 40 seconds.
	wav = append(wav, "WAVEfmt "...)
	wav = binary.LittleEndian.AppendUint32(wav, 16) // format chunk size
	wav = binary.LittleEndian.AppendUint16(wav, 1)  // linear PCM
	wav = binary.LittleEndian.AppendUint16(wav, 1)  // mono
	wav = binary.LittleEndian.AppendUint32(wav, ffmpeg.SpeechSampleRate)
	wav = binary.LittleEndian.AppendUint32(wav, 2*ffmpeg.SpeechSampleRate)
	wav = binary.LittleEndian.AppendUint16(wav, 2)  // block alignment
	wav = binary.LittleEndian.AppendUint16(wav, 16) // bits per sample
	wav = append(wav, "data"...)
	wav = binary.LittleEndian.AppendUint32(wav, uint32(len(pcm))) //nolint:gosec // WindowLength bounds PCM to 40 seconds.
	return os.WriteFile(path, append(wav, pcm...), 0o600)
}
