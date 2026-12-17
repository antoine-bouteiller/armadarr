package transcoding

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Cue is a complete SubRip block. Text retains cue lines separated by LF.
type Cue struct {
	Number     int
	Start, End time.Duration
	Text       string
}

// ParseSRT parses a complete SubRip document, including every cue's text.
func ParseSRT(input []byte) ([]Cue, error) {
	return readSRT(bytes.NewReader(input))
}

// FormatSRT writes the supplied numbers, times and text in canonical SubRip form.
func FormatSRT(cues []Cue) []byte {
	var buf bytes.Buffer
	for _, cue := range cues {
		fmt.Fprintf(&buf, "%d\n%s --> %s\n%s\n\n", cue.Number, formatTimestamp(cue.Start), formatTimestamp(cue.End), cue.Text)
	}
	return buf.Bytes()
}

func formatTimestamp(at time.Duration) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", at/time.Hour, at/time.Minute%60, at/time.Second%60, at/time.Millisecond%1000)
}

var timingLine = regexp.MustCompile(`^(\d{2,}:[0-5]\d:[0-5]\d,\d{3})\s+-->\s+(\d{2,}:[0-5]\d:[0-5]\d,\d{3})(?:\s+X1:\d+ X2:\d+ Y1:\d+ Y2:\d+)?$`)

func timestamp(text string) (time.Duration, error) {
	text = strings.Replace(text, ":", "h", 1)
	text = strings.Replace(text, ":", "m", 1)
	return time.ParseDuration(strings.Replace(text, ",", ".", 1) + "s")
}

func parseSRT(input io.Reader) (int, time.Duration, error) {
	cues, err := readSRT(input)
	var screen time.Duration
	for _, cue := range cues {
		screen += cue.End - cue.Start
	}
	return len(cues), screen, err
}

func readSRT(input io.Reader) ([]Cue, error) {
	reader := bufio.NewReader(input)
	var cues []Cue
	var cue Cue
	var body strings.Builder
	line := 0
	for {
		raw, err := reader.ReadString('\n')
		eof := errors.Is(err, io.EOF)
		if err != nil && !eof {
			return nil, err
		}
		text := strings.TrimSpace(raw)
		switch {
		case text == "":
			if line != 0 && line < 3 {
				return nil, errors.New("incomplete subtitle cue")
			}
		case line == 0:
			number, err := strconv.Atoi(strings.TrimPrefix(text, "\uFEFF"))
			if err != nil || number < 0 {
				return nil, fmt.Errorf("invalid cue number %q", text)
			}
			cue = Cue{Number: number}
			line++
		case line == 1:
			match := timingLine.FindStringSubmatch(text)
			if match == nil {
				return nil, fmt.Errorf("invalid cue timing %q", text)
			}
			start, startErr := timestamp(match[1])
			end, endErr := timestamp(match[2])
			if startErr != nil || endErr != nil || end < start {
				return nil, fmt.Errorf("invalid cue interval %q", text)
			}
			cue.Start, cue.End = start, end
			line++
		default:
			if line == 3 {
				body.WriteByte('\n')
			}
			body.WriteString(strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r"))
			line = 3
		}
		if line == 3 && (text == "" || eof) {
			cue.Text = body.String()
			cues = append(cues, cue)
			body.Reset()
			line = 0
		}
		if eof {
			if len(cues) == 0 || line != 0 {
				return nil, errors.New("no complete subtitle cue")
			}
			return cues, nil
		}
	}
}

func sparse(cues int, screen, duration time.Duration) bool {
	return duration > 0 && (float64(cues)/duration.Minutes() < 3 || float64(screen)/float64(duration) < 0.15)
}
