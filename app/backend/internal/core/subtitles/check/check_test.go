package check

import (
	"bytes"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func TestShapeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		durations                []time.Duration
		full, forced             Verdict
		fullReason, forcedReason string
	}{
		{"too few cues", []time.Duration{5 * time.Second, 5 * time.Second}, Invalid, Passed, "forced_shape", ""},
		{"insufficient screen time", []time.Duration{3 * time.Second, 3 * time.Second, 2999 * time.Millisecond}, Invalid, Passed, "forced_shape", ""},
		{"sum includes overlaps", []time.Duration{3 * time.Second, 3 * time.Second, 3 * time.Second}, Passed, Invalid, "", "full_shape"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cues []transcoding.Cue
			for index, duration := range tc.durations {
				start := time.Duration(index) * time.Second
				cues = append(cues, transcoding.Cue{Number: index + 1, Start: start, End: start + duration, Text: "speech"})
			}
			srt := transcoding.FormatSRT(cues)
			for _, format := range []struct {
				forced  bool
				verdict Verdict
				reason  string
			}{{false, tc.full, tc.fullReason}, {true, tc.forced, tc.forcedReason}} {
				input := Subtitle{SRT: srt, Forced: format.forced}
				got, err := Shape(input, time.Minute)
				if err != nil || got.Verdict != format.verdict || got.Reason != format.reason || got.Repair != nil || !bytes.Equal(got.SRT, srt) {
					t.Fatalf("Shape(forced=%v) = %+v, %v; want %s/%s and original bytes", format.forced, got, err, format.verdict, format.reason)
				}
				wantVerdict, wantReason := format.verdict, format.reason
				if !format.forced && wantVerdict == Passed {
					wantVerdict, wantReason = Inconclusive, "audio_stream"
				}
				got, err = Check(input, time.Minute, Speech{})
				if err != nil || got.Verdict != wantVerdict || got.Reason != wantReason || got.Repair != nil || !bytes.Equal(got.SRT, srt) {
					t.Fatalf("Check(forced=%v) = %+v, %v; want %s/%s and original bytes", format.forced, got, err, wantVerdict, wantReason)
				}
			}
		})
	}
}

func TestShapeOnlyRequiresRuntimeForCompleteSubRip(t *testing.T) {
	valid := []byte("1\n00:00:01,000 --> 00:00:02,000\nSpeech\n\n")
	broken := append(bytes.Clone(valid), "2\n00:00:03,000 --> 00:00:04,000\n"...)
	for _, tc := range []struct {
		name    string
		sub     Subtitle
		runtime time.Duration
		verdict Verdict
		reason  string
		wantErr bool
	}{
		{name: "empty full", verdict: Invalid, reason: "forced_shape"},
		{name: "empty forced", sub: Subtitle{Forced: true}, verdict: Inconclusive, reason: "not_subrip"},
		{name: "malformed final block", sub: Subtitle{SRT: broken}, verdict: Inconclusive, reason: "not_subrip"},
		{name: "zero runtime", sub: Subtitle{SRT: valid}, wantErr: true},
		{name: "negative runtime", sub: Subtitle{SRT: valid}, runtime: -time.Second, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for name, run := range map[string]func(Subtitle, time.Duration) (Result, error){
				"Shape": Shape,
				"Check": func(sub Subtitle, runtime time.Duration) (Result, error) { return Check(sub, runtime, Speech{}) },
			} {
				got, err := run(tc.sub, tc.runtime)
				if tc.wantErr {
					if err == nil || got.Verdict != "" || !bytes.Equal(got.SRT, tc.sub.SRT) {
						t.Errorf("%s() = %+v, %v; want error, no verdict and original bytes", name, got, err)
					}
				} else if err != nil || got.Verdict != tc.verdict || got.Reason != tc.reason || got.Repair != nil || !bytes.Equal(got.SRT, tc.sub.SRT) {
					t.Errorf("%s() = %+v, %v; want %s/%s and original bytes", name, got, err, tc.verdict, tc.reason)
				}
			}
		})
	}
}

func TestCheckRepairsConstantOffsetsAtThresholds(t *testing.T) {
	const runtime = 1200 * time.Second
	reference, speech := generatedSpeech(1200, 1200)
	for _, tc := range []struct {
		name   string
		offset time.Duration
		repair bool
	}{
		{"below repair threshold", 400 * time.Millisecond, false},
		{"at repair threshold", 500 * time.Millisecond, true},
		{"at sync tolerance", 1500 * time.Millisecond, true},
		{"requires confirmation", 5 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cues := shiftCues(reference, tc.offset)
			want := reference
			if tc.offset == 5*time.Second {
				cues = append(cues,
					transcoding.Cue{Number: 5000, Start: time.Second, End: 4 * time.Second, Text: "drop me"},
					transcoding.Cue{Number: 5001, Start: 4 * time.Second, End: 6 * time.Second, Text: "keep me"},
					transcoding.Cue{Number: 5002, Start: 4 * time.Second, End: 5 * time.Second, Text: "drop me too"},
				)
				want = append(slices.Clone(reference), transcoding.Cue{Number: 5001, Start: 0, End: time.Second, Text: "keep me"})
			}
			srt := transcoding.FormatSRT(cues)
			result, err := Check(Subtitle{SRT: srt}, runtime, speech)
			if err != nil || result.Verdict != Passed || result.Reason != "" {
				t.Fatalf("Check() = %s/%s, %v; want passed", result.Verdict, result.Reason, err)
			}
			if !tc.repair {
				if result.Repair != nil || !bytes.Equal(result.SRT, srt) {
					t.Fatal("sub-threshold offset rewrote the input")
				}
				return
			}
			assertFit(t, result.Repair, tc.offset, 1)
			assertCues(t, result.SRT, want)
		})
	}
}

func TestCheckKeepsAnUnconfirmedConstantRepair(t *testing.T) {
	reference, speech := generatedSpeech(1200, 1200)
	cues := append(shiftCues(reference, 140*time.Second), shiftCues(reference, 200*time.Second)...)
	result, err := Check(Subtitle{SRT: transcoding.FormatSRT(cues)}, 1200*time.Second, speech)
	if err != nil || result.Verdict != Inconclusive || result.Reason != "unconfirmed_repair" {
		t.Fatalf("Check() = %s/%s, %v; want inconclusive/unconfirmed_repair", result.Verdict, result.Reason, err)
	}
	assertFit(t, result.Repair, 140*time.Second, 1)
	if math.Abs(result.Repair.Margin-0.405) > 0.002 {
		t.Errorf("initial margin = %.5f; want about 0.405", result.Repair.Margin)
	}
	assertCues(t, result.SRT, append(reference, shiftCues(reference, 60*time.Second)...))
}

func TestCheckRepairsDriftWithoutConfirmingIt(t *testing.T) {
	reference, speech := generatedSpeech(1200, 1200)
	cues := make([]transcoding.Cue, len(reference))
	for index, cue := range reference {
		// The fixture endpoints are whole seconds; build the input on the SRT millisecond grid.
		cue.Start = time.Duration(math.Round(cue.Start.Seconds()*1042.5)) * time.Millisecond
		cue.End = time.Duration(math.Round(cue.End.Seconds()*1042.5)) * time.Millisecond
		cues[index] = cue
	}
	result, err := Check(Subtitle{SRT: transcoding.FormatSRT(cues)}, 1200*time.Second, speech)
	if err != nil || result.Verdict != Inconclusive || result.Reason != "drift" {
		t.Fatalf("Check() = %s/%s, %v; want inconclusive/drift", result.Verdict, result.Reason, err)
	}
	assertFit(t, result.Repair, 0, 1.0425)
	assertCues(t, result.SRT, reference)
}

func TestCheckTruncationUsesTheCorrectedEndAfterStrongFit(t *testing.T) {
	const runtime = 600 * time.Second
	for _, tc := range []struct {
		name    string
		end     int
		verdict Verdict
		reason  string
	}{
		{"early offset is not a missing tail", 555, Passed, ""},
		{"actual missing tail", 460, Invalid, "truncated"},
		{"no usable coverage", 460, Inconclusive, "weak_fit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reference, speech := generatedSpeech(600, tc.end)
			if tc.verdict == Inconclusive {
				speech.Windows = []Window{}
			}
			var early, retained []transcoding.Cue
			for _, cue := range reference {
				if cue.End > 90*time.Second {
					early = append(early, shiftCue(cue, -90*time.Second))
					retained = append(retained, cue)
				}
			}
			// The maximum end, not whichever cue happens to be last, determines truncation.
			slices.Reverse(early)
			slices.Reverse(retained)
			srt := transcoding.FormatSRT(early)
			result, err := Check(Subtitle{SRT: srt}, runtime, speech)
			if err != nil || result.Verdict != tc.verdict || result.Reason != tc.reason {
				t.Fatalf("Check() = %s/%s, %v; want %s/%s", result.Verdict, result.Reason, err, tc.verdict, tc.reason)
			}
			if tc.verdict != Passed {
				if result.Repair != nil || !bytes.Equal(result.SRT, srt) {
					t.Fatal("non-passing tail check rewrote the input")
				}
				return
			}
			assertFit(t, result.Repair, -90*time.Second, 1)
			if math.Abs(result.Repair.Margin-0.638) > 0.002 {
				t.Errorf("margin = %.5f; want about 0.638", result.Repair.Margin)
			}
			assertCues(t, result.SRT, retained)
		})
	}
}

// generatedSpeech uses a whole-second reference that the SRT can represent exactly.
func generatedSpeech(seconds, cueEnd int) ([]transcoding.Cue, Speech) {
	var active [][2]time.Duration
	var cues []transcoding.Cue
	state := uint32(7)
	for second := range seconds {
		state = 1664525*state + 1013904223
		if state>>31 == 0 && second != seconds-1 && second != cueEnd-1 {
			continue
		}
		start := time.Duration(second) * time.Second
		end := start + time.Second
		active = append(active, [2]time.Duration{start, end})
		if second < cueEnd {
			cues = append(cues, transcoding.Cue{Number: len(cues) + 1, Start: start, End: end, Text: "  <i>Speech</i>\n second line  "})
		}
	}
	var speech Speech
	for percent := 6; percent <= 90; percent += 12 {
		start := time.Duration(seconds) * time.Second * time.Duration(percent) / 100
		window := Window{Start: start, Length: 40 * time.Second}
		for _, span := range active {
			if from, to := max(span[0], start), min(span[1], start+window.Length); from < to {
				window.Speech = append(window.Speech, [2]time.Duration{from, to})
			}
		}
		speech.Windows = append(speech.Windows, window)
	}
	return cues, speech
}

func shiftCue(cue transcoding.Cue, offset time.Duration) transcoding.Cue {
	cue.Start += offset
	cue.End += offset
	return cue
}

func shiftCues(cues []transcoding.Cue, offset time.Duration) []transcoding.Cue {
	shifted := make([]transcoding.Cue, len(cues))
	for index, cue := range cues {
		shifted[index] = shiftCue(cue, offset)
	}
	return shifted
}

func assertFit(t *testing.T, got *Fit, offset time.Duration, ratio float64) {
	t.Helper()
	if got == nil || got.Offset != offset || got.Ratio != ratio {
		t.Fatalf("repair = %+v; want offset %s, ratio %.4f", got, offset, ratio)
	}
}

func assertCues(t *testing.T, srt []byte, want []transcoding.Cue) {
	t.Helper()
	got, err := transcoding.ParseSRT(srt)
	if err != nil || len(got) != len(want) {
		t.Fatalf("reparsed repair has %d cues, %v; want %d", len(got), err, len(want))
	}
	for index, cue := range got {
		if cue != want[index] {
			t.Fatalf("reparsed cue %d = %+v; want %+v", index, cue, want[index])
		}
	}
}

func TestCheckKeepsAMissingTailWhenTimingIsAmbiguous(t *testing.T) {
	const runtime = 600 * time.Second
	// Identical pulses repeat every five seconds, so multiple disjoint shifts tie.
	var cues []transcoding.Cue
	for start := time.Duration(0); start < 370*time.Second; start += 5 * time.Second {
		cues = append(cues, transcoding.Cue{Number: len(cues) + 1, Start: start, End: start + 2*time.Second, Text: "speech"})
	}
	var speech Speech
	for start := 36 * time.Second; start < runtime; start += 72 * time.Second {
		window := Window{Start: start, Length: 40 * time.Second}
		pulse := start - start%(5*time.Second)
		for ; pulse < start+window.Length; pulse += 5 * time.Second {
			from, to := max(start, pulse), min(start+window.Length, pulse+2*time.Second)
			if from < to {
				window.Speech = append(window.Speech, [2]time.Duration{from, to})
			}
		}
		speech.Windows = append(speech.Windows, window)
	}
	srt := transcoding.FormatSRT(cues)
	got, err := Check(Subtitle{SRT: srt}, runtime, speech)
	if err != nil || got.Verdict != Inconclusive || got.Reason != "weak_fit" || got.Repair != nil || !bytes.Equal(got.SRT, srt) {
		t.Fatalf("Check() = %s/%s, repair %+v, error %v; want weak fit and unchanged bytes", got.Verdict, got.Reason, got.Repair, err)
	}
}
