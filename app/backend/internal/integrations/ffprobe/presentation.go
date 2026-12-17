package ffprobe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// PresentationRuntime measures the end of the presented video on the
// container clock, using the already-open generation of the file.
func PresentationRuntime(ctx context.Context, file *os.File) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	probe := New("ffprobe")
	output := probeOutput{remaining: outputLimit}
	var media struct {
		Format struct {
			Name     string `json:"format_name"`
			Start    string `json:"start_time"`
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct{} `json:"streams"`
	}
	if err := probe.read(ctx, file, &output, &media,
		"-select_streams", "V", "-show_entries", "format=format_name,start_time,duration:stream=index"); err != nil {
		return 0, err
	}
	start, err := time.ParseDuration(media.Format.Start + "s")
	if err != nil || len(media.Streams) == 0 {
		return 0, errors.New("unknown presentation start or no video stream")
	}

	// The container duration is only a seek hint. Matroska may count from
	// timestamp zero, MOV from presentation start, and audio can outlast video.
	origin := min(start, 0)
	if format, _, _ := strings.Cut(media.Format.Name, ","); format == "mov" {
		origin = start
	}
	var end time.Duration
	err = errNoPresentationFrames
	const tailMargin = 10 * time.Second
	if hint, parseErr := time.ParseDuration(media.Format.Duration + "s"); parseErr == nil && hint > tailMargin {
		offset := hint - tailMargin
		if origin <= math.MaxInt64-offset && origin+offset > start {
			seek := strconv.FormatFloat((origin + offset).Seconds(), 'f', 6, 64)
			end, err = probe.presentationEnd(ctx, file, &output, seek)
		}
	}
	if errors.Is(err, errNoPresentationFrames) {
		end, err = probe.presentationEnd(ctx, file, &output, "")
	}
	if err != nil {
		return 0, err
	}
	if end <= start || (start < 0 && end > math.MaxInt64+start) {
		return 0, errors.New("unknown video presentation end")
	}
	return end - start, nil
}

const presentationPacketLimit = 8192

var errNoPresentationFrames = errors.New("no presented video frames")

func (p *Prober) presentationEnd(ctx context.Context, file *os.File, output *probeOutput, seek string) (time.Duration, error) {
	var video struct {
		Frames []struct {
			PTS      string `json:"pts_time"`
			Duration string `json:"duration_time"`
		} `json:"frames"`
		Streams []struct {
			Packets int `json:"nb_read_packets,string"`
		} `json:"streams"`
	}
	interval := seek + "%+#" + strconv.Itoa(presentationPacketLimit)
	if err := p.read(ctx, file, output, &video, "-select_streams", "V", "-read_intervals", interval,
		"-count_packets", "-show_frames", "-show_entries", "stream=nb_read_packets:frame=pts_time,duration_time"); err != nil {
		return 0, err
	}
	// A probe that hit the packet limit may have stopped before the final frame.
	var packets int
	for _, stream := range video.Streams {
		packets += stream.Packets
	}
	if packets >= presentationPacketLimit {
		return 0, fmt.Errorf("video presentation end not reached within %d packets", presentationPacketLimit)
	}
	if len(video.Frames) == 0 {
		return 0, errNoPresentationFrames
	}
	var end time.Duration
	for index, frame := range video.Frames {
		pts, ptsErr := time.ParseDuration(frame.PTS + "s")
		duration, durationErr := time.ParseDuration(frame.Duration + "s")
		if ptsErr != nil || durationErr != nil || duration <= 0 || pts > math.MaxInt64-duration {
			return 0, fmt.Errorf("unknown presentation timestamp or duration for video frame %d", index)
		}
		if index == 0 || pts+duration > end {
			end = pts + duration
		}
	}
	return end, nil
}
