package check

import (
	"math"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// Timing check and speech sampling parameters.
const (
	WindowCount       = 8
	WindowLength      = 40 * time.Second
	MinSpeechFraction = 0.08
	MinWindows        = 3
	OffsetRange       = 150 * time.Second
	OffsetStep        = 100 * time.Millisecond
	RatioMin          = 0.94
	RatioMax          = 1.06
	RatioStep         = 0.0005
	DisagreeBy        = 2 * time.Second
	MarginMin         = 0.10
	SyncTolerance     = 1500 * time.Millisecond
	RepairMin         = 500 * time.Millisecond //nolint:revive // Min means minimum, not minutes.
	UncoveredMin      = 2

	offsetBins = int(OffsetRange / OffsetStep)
	ratioScale = 1 / RatioStep
	firstRatio = int((RatioMin - 1) * ratioScale)
	lastRatio  = int((RatioMax - 1) * ratioScale)
)

type evidence struct {
	start, midpoint time.Duration
	correlations    []float64 // indexed by shift in bins plus offsetBins
}

func windowEvidence(cues []transcoding.Cue, windows []Window) []evidence {
	var informative []evidence
	for _, window := range windows {
		if window.Length <= OffsetStep/2 {
			continue
		}
		center := window.Start + OffsetStep/2
		// Count centers strictly before the coverage end, even for a partial last bin.
		length := int((window.Length-OffsetStep/2-1)/OffsetStep) + 1
		speech := make([]bool, length)
		for _, interval := range window.Speech {
			markBins(speech, center, interval[0], interval[1])
		}
		var count int
		var runs [][2]int
		start := -1
		for index := 0; index <= len(speech); index++ {
			if index < len(speech) && speech[index] {
				count++
				if start == -1 {
					start = index
				}
			} else if start != -1 {
				runs = append(runs, [2]int{start, index})
				start = -1
			}
		}
		if count == length || float64(count)/float64(length) < MinSpeechFraction {
			continue
		}

		activity := make([]bool, length+2*offsetBins)
		for _, cue := range cues {
			markBins(activity, center-OffsetRange, cue.Start, cue.End)
		}
		informative = append(informative, evidence{
			start: window.Start, midpoint: window.Start + window.Length/2,
			correlations: correlations(activity, runs, count, length),
		})
	}
	return informative
}

func markBins(mask []bool, center, start, end time.Duration) {
	firstAtOrAfter := func(at time.Duration) int {
		if at <= center {
			return 0
		}
		delta := at - center
		if delta < 0 { // A distant timestamp overflowed the duration: past the mask.
			return len(mask)
		}
		return int(min(time.Duration(len(mask)), (delta-1)/OffsetStep+1))
	}
	stop := firstAtOrAfter(end)
	for index := firstAtOrAfter(start); index < stop; index++ {
		mask[index] = true
	}
}

func correlations(activity []bool, runs [][2]int, speechCount, length int) []float64 {
	prefix := make([]int, len(activity)+1)
	for index, active := range activity {
		prefix[index+1] = prefix[index]
		if active {
			prefix[index+1]++
		}
	}
	values := make([]float64, 2*offsetBins+1)
	for index := range values {
		cueCount := prefix[index+length] - prefix[index]
		if cueCount == 0 || cueCount == length {
			continue
		}
		overlap := 0
		for _, run := range runs {
			overlap += prefix[index+run[1]] - prefix[index+run[0]]
		}
		denom := math.Sqrt(float64(speechCount) * float64(length-speechCount) * float64(cueCount) * float64(length-cueCount))
		values[index] = float64(overlap*length-speechCount*cueCount) / denom
	}
	return values
}

type line struct {
	bins, steps int // intercept in bins, slope in units of RatioStep
	score       float64
}

func (fit line) offset() time.Duration { return time.Duration(fit.bins) * OffsetStep }

func (fit line) ratio() float64 { return 1 + float64(fit.steps)*RatioStep }

func (fit line) predictedAt(at time.Duration) float64 {
	return float64(fit.offset()) + float64(at)*float64(fit.steps)/ratioScale
}

func (fit line) largestOffset(windows []evidence) float64 {
	var largest float64
	for _, window := range windows {
		largest = max(largest, math.Abs(fit.predictedAt(window.midpoint)))
	}
	return largest
}

// roundedDrift is the drift term in bins. Work on the integer ratio grid so
// that exactly half a bin rounds to even before the intercept is added.
func roundedDrift(midpoint time.Duration, steps int) time.Duration {
	const period = ratioScale * OffsetStep
	step := time.Duration(steps)
	part := midpoint % period * step
	whole := midpoint/period*step + part/period
	remainder := part % period
	switch {
	case remainder > period/2 || (remainder == period/2 && whole%2 != 0):
		return whole + 1
	case remainder < -period/2 || (remainder == -period/2 && whole%2 != 0):
		return whole - 1
	default:
		return whole
	}
}

func bestLine(windows []evidence, winner *line) (line, bool) {
	var best line
	found := false
	drifts := make([]int, len(windows))
	for steps := firstRatio; steps <= lastRatio; steps++ {
		first, last := -offsetBins, offsetBins
		for index, window := range windows {
			drift := roundedDrift(window.midpoint, steps)
			if drift < -2*time.Duration(offsetBins) || drift > 2*time.Duration(offsetBins) {
				first, last = 1, 0 // no valid intercept for this ratio
				break
			}
			drifts[index] = int(drift)
			first = max(first, -offsetBins-drifts[index])
			last = min(last, offsetBins-drifts[index])
		}
		for bins := first; bins <= last; bins++ {
			candidate := line{bins: bins, steps: steps}
			if winner != nil && !disagrees(candidate, *winner, windows) {
				continue
			}
			for index, window := range windows {
				candidate.score += window.correlations[offsetBins+bins+drifts[index]]
			}
			// Equal scores keep the earlier ratio, then the earlier signed intercept.
			if !found || candidate.score > best.score {
				best, found = candidate, true
			}
		}
	}
	best.score /= float64(len(windows))
	return best, found
}

func disagrees(candidate, winner line, windows []evidence) bool {
	difference := line{bins: candidate.bins - winner.bins, steps: candidate.steps - winner.steps}
	for _, window := range windows {
		if math.Abs(difference.predictedAt(window.midpoint)) <= float64(DisagreeBy) {
			return false
		}
	}
	return true
}

func fitLines(windows []evidence) (line, float64, bool) {
	if len(windows) < MinWindows {
		return line{}, 0, false
	}
	winner, ok := bestLine(windows, nil)
	if !ok {
		return line{}, 0, false
	}
	rivalScore := -1.0
	if rival, ok := bestLine(windows, &winner); ok {
		rivalScore = rival.score
	}
	return winner, winner.score - rivalScore, true
}
