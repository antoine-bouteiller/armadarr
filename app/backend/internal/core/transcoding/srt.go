package transcoding

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var timingLine = regexp.MustCompile(`^(\d{2,}:[0-5]\d:[0-5]\d,\d{3})\s+-->\s+(\d{2,}:[0-5]\d:[0-5]\d,\d{3})(?:\s+X1:\d+ X2:\d+ Y1:\d+ Y2:\d+)?$`)

func timestamp(text string) (time.Duration, error) {
	text = strings.Replace(text, ":", "h", 1)
	text = strings.Replace(text, ":", "m", 1)
	return time.ParseDuration(strings.Replace(text, ",", ".", 1) + "s")
}

// Parse each complete SubRip block, not just lines resembling timestamps.
func parseSRT(input io.Reader) (int, time.Duration, error) {
	r := bufio.NewReader(input)
	line := 0
	count := 0
	var screen time.Duration
	for {
		text, err := r.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, 0, err
		}
		text = strings.TrimSpace(text)
		switch {
		case text == "":
			if line != 0 && line < 3 {
				return 0, 0, errors.New("incomplete subtitle cue")
			}
			line = 0
		case line == 0:
			n, e := strconv.Atoi(strings.TrimPrefix(text, "\uFEFF"))
			if e != nil || n < 0 {
				return 0, 0, fmt.Errorf("invalid cue number %q", text)
			}
			line++
		case line == 1:
			match := timingLine.FindStringSubmatch(text)
			if match == nil {
				return 0, 0, fmt.Errorf("invalid cue timing %q", text)
			}
			start, se := timestamp(match[1])
			end, ee := timestamp(match[2])
			if se != nil || ee != nil || end < start {
				return 0, 0, fmt.Errorf("invalid cue interval %q", text)
			}
			screen += end - start
			line++
		case line == 2:
			count++
			line++
		}
		if errors.Is(err, io.EOF) {
			if count == 0 || line == 1 || line == 2 {
				return 0, 0, errors.New("no complete subtitle cue")
			}
			return count, screen, nil
		}
	}
}

func sparse(cues int, screen, duration time.Duration) bool {
	return duration > 0 && (float64(cues)/duration.Minutes() < 3 || float64(screen)/float64(duration) < 0.15)
}
