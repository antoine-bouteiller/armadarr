// Package ffmpeg writes selected streams from an open source to private stage files.
package ffmpeg

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
)

// Runner invokes one fixed FFmpeg executable.
type Runner struct{ executable string }

// New takes the executable resolved by the caller at startup.
func New(executable string) *Runner { return &Runner{executable} }

// AudioMap identifies an input stream and the codec and language of its output.
type AudioMap struct {
	Input           int
	Codec, Language string
}

// Subtitle maps an absolute stream index to a separate SRT file.
type Subtitle struct {
	Input  int
	Output *os.File
}

// Write starts one process and waits for it, including when ctx is canceled. The
// input whitelist applies only to fd:. Each file: output names an already-open
// private file, rather than resolving the operation directory again by path.
func (r *Runner) Write(ctx context.Context, src, mp4 *os.File, video []int, audio []AudioMap, subtitles []Subtitle) error {
	args := []string{"-nostdin", "-v", "error", "-y", "-protocol_whitelist", "fd", "-i", "fd:"}
	for _, index := range video {
		args = append(args, "-map", fmt.Sprintf("0:%d", index))
	}
	args = append(args, "-c", "copy")
	for ordinal, track := range audio {
		out := strconv.Itoa(ordinal)
		args = append(args, "-map", fmt.Sprintf("0:%d", track.Input), "-c:a:"+out, track.Codec, "-metadata:s:a:"+out, "language="+track.Language)
	}
	args = append(args, "-map_chapters", "-1", "-f", "mp4", "file:/dev/fd/3")
	files := []*os.File{mp4}
	for _, sub := range subtitles {
		args = append(args, "-map", fmt.Sprintf("0:%d", sub.Input), "-c:s", "srt", "-f", "srt", fmt.Sprintf("file:/dev/fd/%d", 3+len(files)))
		files = append(files, sub.Output)
	}
	cmd, err := r.command(ctx, src, args...)
	if err != nil {
		return err
	}
	cmd.ExtraFiles = files
	if _, err := cmd.Output(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("ffmpeg: %w: %s", cmp.Or(ctx.Err(), err), exit.Stderr)
		}
		return err
	}
	return nil
}

func (r *Runner) command(ctx context.Context, src *os.File, args ...string) (*exec.Cmd, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind ffmpeg input: %w", err)
	}
	cmd := exec.CommandContext(ctx, r.executable, args...) //nolint:gosec // Inputs are bound descriptors.
	cmd.Stdin = src
	return cmd, nil
}
