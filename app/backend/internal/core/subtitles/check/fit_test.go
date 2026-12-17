package check

import (
	"math"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func TestDriftRoundsHalfBinsToEvenBeforeAddingIntercept(t *testing.T) {
	for _, tc := range []struct {
		midpoint time.Duration
		want     time.Duration // shift in bins
	}{
		{100*time.Second - time.Nanosecond, 0},
		{100 * time.Second, 0},
		{100*time.Second + time.Nanosecond, 1},
		{300*time.Second - time.Nanosecond, 1},
		{300 * time.Second, 2},
		{500 * time.Second, 2},
	} {
		if got := roundedDrift(tc.midpoint, 1); got != tc.want {
			t.Errorf("roundedDrift(%s, 1) = %d bins; want %d", tc.midpoint, got, tc.want)
		}
		if got := roundedDrift(tc.midpoint, -1); got != -tc.want {
			t.Errorf("roundedDrift(%s, -1) = %d bins; want %d", tc.midpoint, got, -tc.want)
		}
	}
}

func TestWindowCorrelationUsesHalfOpenActivityAndActualCoverage(t *testing.T) {
	const start = 10 * time.Second
	const first = start + 50*time.Millisecond
	const second = start + 150*time.Millisecond
	const third = start + 250*time.Millisecond
	cues := []transcoding.Cue{
		{Start: second, End: third},
		{Start: second, End: third + time.Millisecond}, // overlap at the second center
	}
	windows := []Window{{Start: start, Length: 250 * time.Millisecond, Speech: [][2]time.Duration{{first, second}}}}
	evidence := windowEvidence(cues, windows)
	if len(evidence) != 1 {
		t.Fatalf("got %d informative windows; want 1", len(evidence))
	}
	for _, tc := range []struct {
		shift int
		want  float64
	}{{-1, 0}, {0, -1}, {1, 0}, {2, 1}} {
		if got := evidence[0].correlations[offsetBins+tc.shift]; got != tc.want {
			t.Errorf("correlation at shift %d = %f; want %f", tc.shift, got, tc.want)
		}
	}
}

func TestWindowRequiresNonconstantSpeechAndMinimumSpeechFraction(t *testing.T) {
	windows := []Window{
		{Length: 2500 * time.Millisecond, Speech: [][2]time.Duration{{0, 100 * time.Millisecond}}},
		{Start: 3 * time.Second, Length: 2500 * time.Millisecond, Speech: [][2]time.Duration{{3 * time.Second, 3200 * time.Millisecond}}},
		{Start: 6 * time.Second, Length: 2500 * time.Millisecond, Speech: [][2]time.Duration{{6 * time.Second, 8500 * time.Millisecond}}},
	}
	informative := windowEvidence(nil, windows)
	if len(informative) != 1 || informative[0].start != 3*time.Second {
		t.Fatal("only the second window, at exactly 8% speech, should be informative")
	}
}

func TestFitMarginForTruncatedReference(t *testing.T) {
	cues, speech := generatedSpeech(600, 460)
	var early []transcoding.Cue
	for _, cue := range cues {
		if cue.End > 90*time.Second {
			early = append(early, shiftCue(cue, -90*time.Second))
		}
	}
	fit, margin, ok := fitLines(windowEvidence(early, speech.Windows))
	if !ok || fit.offset() != -90*time.Second || fit.ratio() != 1 || math.Abs(margin-0.465) > 0.002 {
		t.Fatalf("fit = %s, %.4f; margin = %.5f; ok = %v; want −90s, 1.0000, margin about 0.465", fit.offset(), fit.ratio(), margin, ok)
	}
}
