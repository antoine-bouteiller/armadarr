package ffmpeg

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// SpeechSampleRate is the clock of the signed 16-bit mono PCM from AudioWindow.
const SpeechSampleRate = 16000

const (
	preroll      = 2 * time.Second
	samplePeriod = time.Second / SpeechSampleRate
	// Millisecond-rounded timestamps, as in MP4 remuxed from Matroska, overlap
	// decoded frames by up to 1 ms, plus one sample of resampling.
	roundingOverlap = SpeechSampleRate/1000 + 1
)

// AudioWindow decodes an absolute stream index from the open descriptor. The
// returned PCM starts at start on the container's presentation clock and ends
// at the last covered sample or end, whichever comes first. Nil PCM without an
// error means there was no usable coverage.
func AudioWindow(ctx context.Context, src *os.File, index int, start, end time.Duration) ([]byte, error) {
	if start < 0 || end <= start {
		return nil, errors.New("invalid audio window")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// FFmpeg emits timestamp/length pairs before PCM encoding; the raw muxer
	// emits only the samples. Keep the timeline anonymous and descriptor-bound.
	timeline, err := os.CreateTemp("", "armadarr-pcm-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = timeline.Close() }()
	if err := os.Remove(timeline.Name()); err != nil {
		return nil, err
	}

	args := []string{"-nostdin", "-v", "error", "-xerror", "-copyts", "-start_at_zero"}
	seek := max(0, start-preroll)
	if seek > 0 {
		// Accurate input seeking can drop the packet straddling the crop.
		args = append(args, "-noaccurate_seek", "-ss", ffmpegTime(seek))
	}
	args = append(args, "-protocol_whitelist", "fd", "-i", "fd:", "-map", fmt.Sprintf("0:%d", index),
		"-af", "aresample=16000,atrim=start="+ffmpegTime(seek), "-ac", "1", "-to", ffmpegTime(end),
		"-enc_time_base", "1/16000", "-stats_enc_pre", "pipe:3", "-stats_enc_pre_fmt", "{pts} {tb} {samp}",
		"-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
	cmd, err := New("ffmpeg").command(ctx, src, args...)
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{timeline}
	pcm, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("ffmpeg audio: %w: %s", cmp.Or(ctx.Err(), err), exit.Stderr)
		}
		return nil, fmt.Errorf("ffmpeg audio: %w", cmp.Or(ctx.Err(), err))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := timeline.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	first := int64(start / samplePeriod)
	if start%samplePeriod != 0 {
		first++
	}
	last := first + int64((end-start)/samplePeriod)
	return cropPCM(timeline, pcm, first, last, seek > 0)
}

func ffmpegTime(value time.Duration) string {
	return strconv.FormatFloat(value.Seconds(), 'f', 6, 64)
}

func cropPCM(timeline io.Reader, pcm []byte, first, last int64, sought bool) ([]byte, error) {
	rows := bufio.NewScanner(timeline)
	var result []byte
	var previousEnd int64
	firstFrame := true
	for rows.Scan() {
		fields := strings.Fields(rows.Text())
		if len(fields) != 3 || fields[1] != "1/16000" {
			return nil, errors.New("unexpected FFmpeg audio timeline")
		}
		pts, err := strconv.ParseInt(fields[0], 10, 64)
		// Stay within the representable duration range, including excluding
		// AV_NOPTS_VALUE. Unanchored or overlapping frames cannot prove a gap.
		if err != nil || pts < int64(-1<<63/samplePeriod) || pts > int64((1<<63-1)/samplePeriod) {
			return nil, nil
		}
		samples, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || samples <= 0 || samples > int64(len(pcm)/2) {
			return nil, errors.New("FFmpeg timestamp and PCM sample counts differ")
		}
		frame := pcm[:samples*2]
		pcm = pcm[samples*2:]
		if overlap := previousEnd - pts; !firstFrame && overlap > 0 && overlap <= roundingOverlap && overlap < samples {
			frame, pts, samples = frame[overlap*2:], previousEnd, samples-overlap
		}
		if (firstFrame && sought && pts > first) || (!firstFrame && pts < previousEnd) {
			return nil, nil
		}
		firstFrame = false
		previousEnd = pts + samples
		from, until := max(pts, first), min(previousEnd, last)
		if from < until {
			// Only a source frame in the crop can justify extending coverage,
			// filling both leading and internal gaps, but never an EOF tail.
			covered := first + int64(len(result)/2)
			result = append(result, make([]byte, (from-covered)*2)...)
			result = append(result, frame[(from-pts)*2:(until-pts)*2]...)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(pcm) != 0 {
		return nil, errors.New("FFmpeg PCM is missing presentation timestamps")
	}
	return result, nil
}
