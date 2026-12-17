package importing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

type torrentSubtitle struct {
	stagedSubtitle
	normalizedSDH bool
	rewritten     []byte
}

func (sub torrentSubtitle) writeStage(ctx context.Context, stage *os.Root, mode string) error {
	if sub.rewritten == nil {
		return stageHardlinkOrCopy(ctx, *sub.source, mode, stage, sub.stage)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := stage.OpenFile(sub.stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(sub.rewritten)
	return errors.Join(err, file.Close())
}

// checkTorrentSidecars checks shape on the playback clock of the video being published.
func checkTorrentSidecars(ctx context.Context, stage *os.Root, src *os.File, mp4 string, sidecars []inspectedSidecar) ([]torrentSubtitle, error) {
	var runtime time.Duration
	var accepted []torrentSubtitle
	for _, sidecar := range sidecars {
		sub := torrentSubtitle{stagedSubtitle: stagedSubtitle{
			extension: sidecar.Extension, source: &sidecar.Source,
			SubtitleFile: library.SubtitleFile{Language: sidecar.Language, Forced: sidecar.Forced, HearingImpaired: sidecar.HearingImpaired, Origin: "external"},
		}}
		if !strings.EqualFold(sidecar.Extension, ".srt") {
			accepted = append(accepted, sub)
			continue
		}
		if runtime == 0 {
			var err error
			runtime, err = importRuntime(ctx, stage, src, mp4)
			if err != nil {
				return nil, publishProblem{activity.ImportTranscodeFailed, fmt.Errorf("measure presentation runtime: %w", err)}
			}
		}
		data, err := readTorrentSubtitle(ctx, sidecar.Source)
		if err != nil {
			return nil, err
		}
		clean := data
		if !sidecar.Forced {
			clean = subtitles.StripHearingImpaired(data)
		}
		shape, err := check.Shape(check.Subtitle{SRT: clean, Forced: sidecar.Forced}, runtime)
		if err != nil {
			return nil, publishProblem{activity.ImportTranscodeFailed, err}
		}
		if shape.Verdict == check.Invalid {
			slog.WarnContext(ctx, "skipping torrent subtitle with invalid shape", "file", sidecar.Source.Name, "reason", shape.Reason)
			continue
		}
		if !sidecar.Forced && shape.Verdict == check.Passed {
			sub.normalizedSDH, sub.HearingImpaired = sub.HearingImpaired, false
			if !bytes.Equal(clean, data) {
				sub.rewritten = clean
			}
		}
		accepted = append(accepted, sub)
	}
	return accepted, nil
}

func importRuntime(ctx context.Context, stage *os.Root, src *os.File, mp4 string) (time.Duration, error) {
	if mp4 == "" {
		return ffprobe.PresentationRuntime(ctx, src)
	}
	file, err := stage.Open(mp4)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	return ffprobe.PresentationRuntime(ctx, file)
}

func readTorrentSubtitle(ctx context.Context, source sourceFile) ([]byte, error) {
	file, err := source.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(stagingReader{ctx, file}, source.Identity.SizeBytes))
	if err != nil {
		return nil, err
	}
	current, err := openFileIdentity(file)
	if err != nil {
		return nil, err
	}
	if current != source.Identity || int64(len(data)) != source.Identity.SizeBytes {
		return nil, fmt.Errorf("subtitle source changed during read: %q", source.Name)
	}
	return data, nil
}
