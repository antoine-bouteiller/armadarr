package transcoding

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffmpeg"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

type (
	// Sidecar describes an extracted SRT relative to the operation root.
	Sidecar struct {
		Path, Language          string
		Forced, HearingImpaired bool
	}
	// Prepared contains only validated stages; empty StagedMP4 means unchanged.
	Prepared struct {
		StagedMP4 string
		Snapshot  ffprobe.Snapshot
		Sidecars  []Sidecar
	}
	// Preparer shares the startup-resolved probe and encoder between callers.
	Preparer struct {
		probe   *ffprobe.Prober
		encoder *ffmpeg.Runner
	}
)

// NewPreparer binds the media tools to use for preparation.
func NewPreparer(probe *ffprobe.Prober, encoder *ffmpeg.Runner) *Preparer {
	return &Preparer{probe, encoder}
}

// PrepareFile probes the open file afresh, including for a candidate discovered from a catalog snapshot.
func (p *Preparer) PrepareFile(ctx context.Context, src *os.File, original string, languages library.Languages, stage *os.Root) (Prepared, error) {
	snap, err := p.probe.Probe(ctx, src)
	if err != nil {
		return Prepared{}, err
	}
	plan, err := Select(filepath.Ext(src.Name()), snap, original, languages)
	if err != nil {
		return Prepared{}, err
	}
	return p.Prepare(ctx, src, snap, plan, stage)
}

// Prepare applies a plan obtained from Select for this source. Paths are relative to
// the caller's private operation root. On success the publisher owns the files.
func (p *Preparer) Prepare(ctx context.Context, src *os.File, snapshot ffprobe.Snapshot, plan StreamPlan, stage *os.Root) (prepared Prepared, err error) {
	if err := ctx.Err(); err != nil {
		return Prepared{}, err
	}
	if !plan.Rewrite {
		return Prepared{Snapshot: snapshot}, nil
	}
	duration, err := p.probe.Duration(ctx, src)
	if err != nil {
		return Prepared{}, err
	}
	var files []*os.File
	var names []string
	create := func(name string) (*os.File, error) {
		f, err := stage.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err == nil {
			files = append(files, f)
			names = append(names, name)
		}
		return f, err
	}
	defer func() {
		for _, f := range files {
			if closeErr := f.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}
		if err != nil {
			prepared = Prepared{}
			for _, name := range names {
				if removeErr := stage.Remove(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
					err = errors.Join(err, removeErr)
				}
			}
		}
	}()
	base := filepath.Base(src.Name())
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	result := Prepared{StagedMP4: stem + ".mp4"}
	mp4, err := create(result.StagedMP4)
	if err != nil {
		return Prepared{}, err
	}
	var subs []ffmpeg.Subtitle
	for _, sub := range plan.Subtitles {
		sidecar := Sidecar{Language: sub.Language, Forced: sub.Forced, HearingImpaired: sub.HearingImpaired}
		sidecar.Path = sidecar.filename(stem)
		f, err := create(sidecar.Path)
		if err != nil {
			return Prepared{}, err
		}
		subs = append(subs, ffmpeg.Subtitle{Input: sub.Input, Output: f})
		result.Sidecars = append(result.Sidecars, sidecar)
	}
	if err := p.encoder.Write(ctx, src, mp4, plan.Video, plan.Audio, subs); err != nil {
		return Prepared{}, err
	}
	// Reading an unlinked descriptor can still succeed. The publisher needs names
	// that refer to the same files whose contents we validate.
	for i, file := range files {
		current, err := stage.Lstat(names[i])
		if err != nil {
			return Prepared{}, err
		}
		bound, err := file.Stat()
		if err != nil {
			return Prepared{}, err
		}
		if !os.SameFile(current, bound) {
			return Prepared{}, fmt.Errorf("staged file %q changed", names[i])
		}
	}
	result.Snapshot, err = p.probe.Probe(ctx, mp4)
	if err != nil {
		return Prepared{}, fmt.Errorf("probe staged MP4: %w", err)
	}
	if err := validateTracks(snapshot, result.Snapshot, plan); err != nil {
		return Prepared{}, err
	}
	outputDuration, err := p.probe.Duration(ctx, mp4)
	if err != nil {
		return Prepared{}, err
	}
	if (duration - outputDuration).Abs() > time.Second {
		return Prepared{}, fmt.Errorf("duration changed from %s to %s", duration, outputDuration)
	}
	for i, sub := range subs {
		if _, err := sub.Output.Seek(0, 0); err != nil {
			return Prepared{}, err
		}
		cues, screen, err := parseSRT(sub.Output)
		if err != nil {
			return Prepared{}, err
		}
		side := &result.Sidecars[i]
		if !side.Forced && sparse(cues, screen, duration) {
			side.Forced = true
			name := side.filename(stem)
			if _, err := create(name); err != nil {
				return Prepared{}, err
			}
			if err := stage.Rename(side.Path, name); err != nil {
				return Prepared{}, err
			}
			side.Path = name
		}
	}
	if err := ctx.Err(); err != nil {
		return Prepared{}, err
	}
	return result, nil
}

func validateTracks(src, out ffprobe.Snapshot, plan StreamPlan) error {
	if out.Container != mp4Container {
		return fmt.Errorf("unexpected staged container %q", out.Container)
	}
	if len(out.Tracks) != len(plan.Video)+len(plan.Audio) {
		return fmt.Errorf("unexpected number of staged tracks: %d", len(out.Tracks))
	}
	codecs := make(map[int]string, len(src.Tracks))
	for _, track := range src.Tracks {
		codecs[track.Index] = track.Codec
	}
	for i, index := range plan.Video {
		track := out.Tracks[i]
		if track.Kind != "video" || track.Codec != codecs[index] {
			return fmt.Errorf("unexpected staged video %d: %s %s", i, track.Kind, track.Codec)
		}
	}
	for i, mapping := range plan.Audio {
		track := out.Tracks[len(plan.Video)+i]
		codec := mapping.Codec
		if codec == "copy" {
			codec = codecs[mapping.Input]
		}
		if track.Kind != "audio" || track.Codec != codec {
			return fmt.Errorf("unexpected staged audio %d: %s %s", i, track.Kind, track.Codec)
		}
		if track.Language != mapping.Language {
			return fmt.Errorf("unexpected staged audio %d language %q", i, track.Language)
		}
	}
	return nil
}

func (s Sidecar) filename(stem string) string {
	name := stem + "." + s.Language
	if s.Forced {
		name += ".forced"
	}
	if s.HearingImpaired {
		name += ".sdh"
	}
	return name + ".srt"
}
