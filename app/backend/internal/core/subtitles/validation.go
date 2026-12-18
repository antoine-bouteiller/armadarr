package subtitles

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

type timing struct {
	video   check.Video
	runtime time.Duration
	speech  *check.Speech
}

func (o observation) timing(file *os.File) timing {
	return timing{video: check.Video{File: file, Snapshot: o.file.Snapshot, OriginalLanguage: o.title.OriginalLanguage}}
}

func (batch *timing) judge(ctx context.Context, sub check.Subtitle, detector check.VAD) (check.Result, error) {
	if len(sub.SRT) == 0 {
		return check.Shape(sub, 0)
	}
	if batch.runtime == 0 {
		runtime, err := ffprobe.PresentationRuntime(ctx, batch.video.File)
		if err != nil {
			// An unparseable library file has a shape verdict independent of runtime.
			if shape, shapeErr := check.Shape(sub, 0); shapeErr == nil {
				return shape, nil
			}
			return check.Result{}, err
		}
		batch.runtime = runtime
	}
	shape, err := check.Shape(sub, batch.runtime)
	if err != nil || sub.Forced || shape.Verdict != check.Passed {
		return shape, err
	}
	if batch.speech == nil {
		speech, err := check.Sample(ctx, batch.video, batch.runtime, detector)
		if err != nil {
			return check.Result{}, err
		}
		batch.speech = &speech
	}
	return check.Check(sub, batch.runtime, *batch.speech)
}

type track struct {
	row        library.SubtitleFile
	generation library.FileIdentity
	raw        []byte
}

func (o observation) readTrack(sub library.SubtitleFile) (track, error) {
	if sub.Path == o.file.Path {
		return track{}, errStale
	}
	file, generation, err := o.open(sub.Path)
	if err != nil {
		return track{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	if err != nil {
		return track{}, err
	}
	return track{row: sub, generation: generation, raw: raw}, nil
}

func (original track) unchanged(current observation) error {
	row, err := current.sidecar(original.row.ID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(row, original.row) {
		return errStale
	}
	latest, err := current.readTrack(row)
	if err != nil {
		return err
	}
	if latest.generation != original.generation || !bytes.Equal(latest.raw, original.raw) {
		return errStale
	}
	return nil
}

// Check validates the actual library bytes without stripping or otherwise changing their text.
func (s *Service) Check(ctx context.Context, id int32) (check.Result, error) {
	var before observation
	var file *os.File
	var input track
	err := s.catalog.WithSubtitleLock(ctx, func() error {
		var sub library.SubtitleFile
		var err error
		before, file, sub, err = s.forSidecar(ctx, id)
		if err != nil {
			return err
		}
		input, err = before.readTrack(sub)
		if err != nil {
			_ = file.Close()
		}
		return err
	})
	if err != nil {
		return check.Result{}, err
	}
	defer file.Close()
	batch := before.timing(file)
	result, err := batch.judge(ctx, check.Subtitle{SRT: input.raw, Forced: input.row.Forced}, s.detector)
	if err != nil {
		return check.Result{}, err
	}
	sub := input.row
	sub.Verdict = string(result.Verdict)
	if !sub.MatchesIdentity(input.generation) && sub.Origin == "provider" {
		sub.Origin = "external"
		sub.Provider = ""
		sub.ProviderSubtitleID = ""
	}
	if result.Repair == nil {
		err = s.catalog.WithSubtitleLock(ctx, func() error {
			current, err := s.current(ctx, before, false)
			if err != nil {
				return err
			}
			if err := input.unchanged(current); err != nil {
				return err
			}
			return s.saveVerdict(ctx, current, sub, input.generation, result.Reason)
		})
	} else {
		err = s.publish(ctx, before, sub.Path, result.SRT, issueChange{sidecar: sub.Path, reason: result.Reason}, func(current observation) (*library.FileIdentity, error) {
			return &input.generation, input.unchanged(current)
		}, func(txn pgx.Tx, generation library.FileIdentity) error {
			queries := s.queries.WithTx(txn)
			if err := before.verdict(ctx, queries, sub, generation, result.Reason); err != nil {
				return err
			}
			return before.event(ctx, queries, "subtitle_repaired", filepath.Base(sub.Path), historyData{Language: sub.Language})
		})
	}
	if err != nil {
		return check.Result{}, err
	}
	return result, nil
}
