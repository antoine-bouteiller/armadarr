// Package check classifies SubRip shape and checks timing against video speech.
package check

import (
	"errors"
	"math"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// Verdict is the outcome of a successful check, separate from operational errors.
type Verdict string

// The three verdicts distinguish proven shape or timing, rejection, and uncertainty.
const (
	Passed       Verdict = "passed"
	Invalid      Verdict = "invalid"
	Inconclusive Verdict = "inconclusive"
)

// Subtitle supplies the exact sidecar bytes and its requested shape.
type Subtitle struct {
	SRT    []byte
	Forced bool
}

// Speech is the sampled speech of one video, shared across its candidates.
type Speech struct {
	Windows []Window // nil: no unique original-language stream; empty non-nil: no coverage
}

// Window describes decoded coverage and speech on the video presentation clock.
type Window struct {
	Start, Length time.Duration
	Speech        [][2]time.Duration // half-open media-time intervals
}

// Result carries the verdict and the bytes to keep, repaired only when Repair is set.
type Result struct {
	Verdict Verdict
	Reason  string
	Repair  *Fit
	SRT     []byte
}

// Fit maps subtitle time to media time as (t − Offset) / Ratio.
type Fit struct {
	Offset time.Duration // positive means the subtitle is late
	Ratio  float64
	Margin float64
}

// Shape classifies only subtitle density and always leaves the input bytes unchanged on success.
func Shape(sub Subtitle, runtime time.Duration) (Result, error) {
	result, _, err := shape(sub, runtime)
	return result, err
}

func shape(sub Subtitle, runtime time.Duration) (Result, []transcoding.Cue, error) {
	result := Result{SRT: sub.SRT}
	if len(sub.SRT) == 0 && !sub.Forced {
		result.Verdict, result.Reason = Invalid, "forced_shape"
		return result, nil, nil
	}
	cues, err := transcoding.ParseSRT(sub.SRT)
	if err != nil {
		result.Verdict, result.Reason = Inconclusive, "not_subrip"
		return result, nil, nil
	}
	if runtime <= 0 {
		return result, nil, errors.New("unknown video runtime")
	}
	var screen time.Duration
	for _, cue := range cues {
		// Sum overlaps too, but saturate at runtime to avoid overflowing the duration.
		screen += min(cue.End-cue.Start, runtime-screen)
	}
	sparse := float64(len(cues))/runtime.Minutes() < 3 || float64(screen)/float64(runtime) < 0.15
	switch {
	case sparse && !sub.Forced:
		result.Verdict, result.Reason = Invalid, "forced_shape"
	case !sparse && sub.Forced:
		result.Verdict, result.Reason = Invalid, "full_shape"
	default:
		result.Verdict = Passed
	}
	return result, cues, nil
}

// Check judges a subtitle against the supplied video speech without I/O.
func Check(sub Subtitle, runtime time.Duration, speech Speech) (Result, error) {
	result, cues, err := shape(sub, runtime)
	if err != nil || result.Verdict != Passed || sub.Forced {
		return result, err
	}
	if speech.Windows == nil {
		result.Verdict, result.Reason = Inconclusive, "audio_stream"
		return result, nil
	}
	windows := windowEvidence(cues, speech.Windows)
	fit, margin, ok := fitLines(windows)
	if !ok || margin < MarginMin {
		result.Verdict, result.Reason = Inconclusive, "weak_fit"
		return result, nil
	}
	if truncated(cues, windows, fit) {
		result.Verdict, result.Reason = Invalid, "truncated"
		return result, nil
	}
	offset := fit.largestOffset(windows)
	if offset < float64(RepairMin) {
		return result, nil
	}
	repairedSRT, repairedCues := repair(cues, fit)
	if repairedCues == nil {
		result.Verdict, result.Reason = Inconclusive, "unconfirmed_repair"
		return result, nil
	}
	result.SRT = repairedSRT
	result.Repair = &Fit{Offset: fit.offset(), Ratio: fit.ratio(), Margin: margin}
	if offset <= float64(SyncTolerance) {
		return result, nil
	}
	if fit.steps != 0 {
		result.Verdict, result.Reason = Inconclusive, "drift"
		return result, nil
	}
	windows = windowEvidence(repairedCues, speech.Windows)
	residual, residualMargin, ok := fitLines(windows)
	if !ok || residualMargin < MarginMin || residual.largestOffset(windows) > float64(SyncTolerance) {
		result.Verdict, result.Reason = Inconclusive, "unconfirmed_repair"
	}
	return result, nil
}

func truncated(cues []transcoding.Cue, windows []evidence, fit line) bool {
	var lastEnd time.Duration
	for _, cue := range cues {
		lastEnd = max(lastEnd, cue.End)
	}
	uncovered := 0
	for _, window := range windows {
		// Compare the window start on the cue timeline, avoiding rounding the mapped cue end.
		if float64(window.start-lastEnd)+fit.predictedAt(window.start) >= 0 {
			uncovered++
		}
	}
	return uncovered >= UncoveredMin
}

func repair(cues []transcoding.Cue, fit line) ([]byte, []transcoding.Cue) {
	// Cue endpoints and the offset are integral milliseconds. Round the inverse
	// transform on the integer ratio grid (a positive half-millisecond rounds up).
	units := int64(ratioScale) + int64(fit.steps)
	offset := fit.offset().Milliseconds()
	toMillis := func(at time.Duration) int64 {
		delta := max(0, at.Milliseconds()-offset)
		return (delta*ratioScale + units/2) / units
	}
	kept := make([]transcoding.Cue, 0, len(cues))
	for _, cue := range cues {
		if cue.End <= fit.offset() {
			continue
		}
		end := toMillis(cue.End)
		if end > math.MaxInt64/int64(time.Millisecond) {
			return nil, nil
		}
		cue.Start = time.Duration(toMillis(cue.Start)) * time.Millisecond
		cue.End = time.Duration(end) * time.Millisecond
		kept = append(kept, cue)
	}
	srt := transcoding.FormatSRT(kept)
	reparsed, err := transcoding.ParseSRT(srt)
	if err == nil {
		for _, cue := range reparsed {
			if cue.End > cue.Start {
				return srt, reparsed
			}
		}
	}
	return nil, nil
}
