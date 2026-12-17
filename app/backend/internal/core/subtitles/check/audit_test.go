package check

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

const auditSample = time.Second / 16000

type auditLabel struct {
	at, offset time.Duration
	present    bool
}

type auditTrack struct {
	id      string
	runtime time.Duration
	inSync  bool
	cues    []transcoding.Cue
	speech  Speech
	labels  []auditLabel
}

func TestPackagedSpeechAudit(t *testing.T) {
	tracks := readSpeechAudit(t) // Verify every reference row before running the checker.
	var passed, inSyncPassed, invalid, inconclusive, scored, excluded, overTolerance int
	var maxPassedResidual time.Duration
	for _, track := range tracks {
		input := transcoding.FormatSRT(track.cues)
		result, err := Check(Subtitle{SRT: input}, track.runtime, track.speech)
		if err != nil {
			t.Fatalf("track %s: Check: %v", track.id, err)
		}
		switch result.Verdict {
		case Passed:
			passed++
			if track.inSync {
				inSyncPassed++
			}
		case Invalid:
			invalid++
		case Inconclusive:
			inconclusive++
		default:
			t.Fatalf("track %s: unexpected verdict %q", track.id, result.Verdict)
		}

		if result.Verdict != Passed && track.id != "137" && track.id != "144" {
			checkAuditCase(t, track.id, result, bytes.Equal(input, result.SRT), 0, 0, false)
			continue
		}
		output, err := transcoding.ParseSRT(result.SRT)
		if err != nil {
			t.Fatalf("track %s: scored bytes are not a complete SubRip document: %v", track.id, err)
		}
		starts, ends := auditCueAnchors(t, track.id, track.cues, output)
		var withinSecond, labelled int
		var maxError time.Duration
		towardReference := true
		for i, label := range track.labels {
			if !label.present {
				continue
			}
			if track.id == "121" && i == 7 {
				excluded++ // Audio description matched unrelated cues at this one reference point.
				continue
			}
			if len(starts) < 2 || len(ends) < 2 {
				t.Fatalf("track %s: too few matching cue endpoints to score the returned timing", track.id)
			}
			labelled++
			originalTime := label.at + label.offset
			residual := max(absAuditTime(auditMappedTime(starts, originalTime)-label.at),
				absAuditTime(auditMappedTime(ends, originalTime)-label.at))
			maxError = max(maxError, residual)
			if residual <= time.Second {
				withinSecond++
			}
			towardReference = towardReference && residual < absAuditTime(label.offset)
			if result.Verdict == Passed {
				scored++
				maxPassedResidual = max(maxPassedResidual, residual)
				if residual > SyncTolerance {
					overTolerance++
					t.Errorf("track %s window %d: passed with reparsed residual %s, tolerance %s", track.id, i, residual, SyncTolerance)
				}
			}
		}
		checkAuditCase(t, track.id, result, bytes.Equal(input, result.SRT), withinSecond, labelled, towardReference)
		if track.id == "96" || track.id == "137" || track.id == "144" {
			t.Logf("track %s: %d/%d within 1s, max residual %s, repair %+v", track.id, withinSecond, labelled, maxError, result.Repair)
		}
	}
	if inSyncPassed < 110 {
		t.Errorf("in-sync tracks passed: %d/140; want at least 110", inSyncPassed)
	}
	t.Logf("tracks=%d passed=%d invalid=%d inconclusive=%d in-sync passed=%d/140; passed labelled windows scored=%d excluded=%d over tolerance=%d max residual=%s",
		len(tracks), passed, invalid, inconclusive, inSyncPassed, scored, excluded, overTolerance, maxPassedResidual)
}

func checkAuditCase(t *testing.T, id string, result Result, unchanged bool, withinSecond, labelled int, towardReference bool) {
	t.Helper()
	switch id {
	case "96": // Fleabag S01E05: large constant offset, not a missing tail.
		if result.Verdict != Passed || result.Repair == nil ||
			absAuditTime(absAuditTime(result.Repair.Offset)-87500*time.Millisecond) > 500*time.Millisecond || labelled != 8 || !towardReference {
			t.Errorf("track %s (Fleabag S01E05): %s/%s, repair %+v, %d labels, toward reference %t; want passed with an 87.5 ± 0.5s repair toward all references",
				id, result.Verdict, result.Reason, result.Repair, labelled, towardReference)
		}
	case "137", "144": // Suits S02E16 and S03E09: repairs align cues but do not confirm drift.
		if result.Verdict != Inconclusive || result.Reason != "drift" || result.Repair == nil ||
			result.Repair.Ratio < 0.9955 || result.Repair.Ratio > 0.9975 || withinSecond < 7 {
			t.Errorf("track %s (Suits drift): %s/%s, repair %+v, %d/%d within 1s; want inconclusive/drift, ratio 0.9965 ± 0.001 and at least 7 labelled windows within 1s",
				id, result.Verdict, result.Reason, result.Repair, withinSecond, labelled)
		}
	case "74", "79", "85", "90": // Desperate Housewives S01E04, S01E09, S01E15 and S01E20.
		t.Logf("track %s (Desperate Housewives): %s/%s", id, result.Verdict, result.Reason)
		if result.Verdict == Passed {
			t.Errorf("track %s (Desperate Housewives): want a non-passing verdict", id)
		}
	case "p34": // The source contains reversed endpoints; keep them rather than fixing the fixture.
		t.Logf("track %s (reversed source intervals): %s/%s", id, result.Verdict, result.Reason)
		if result.Verdict != Inconclusive || result.Reason != "not_subrip" || result.Repair != nil || !unchanged {
			t.Errorf("track %s: %s/%s, repair %+v, bytes unchanged %t; want inconclusive/not_subrip and the original bytes",
				id, result.Verdict, result.Reason, result.Repair, unchanged)
		}
	case "123": // Suits S02E01: wrong episode, weak evidence leaves the bytes alone.
		t.Logf("track %s (Suits S02E01): %s/%s", id, result.Verdict, result.Reason)
		if result.Verdict != Inconclusive || result.Reason != "weak_fit" || result.Repair != nil || !unchanged {
			t.Errorf("track %s (Suits S02E01): %s/%s, repair %+v, bytes unchanged %t; want inconclusive/weak_fit and the original bytes",
				id, result.Verdict, result.Reason, result.Repair, unchanged)
		}
	}
}

type auditAnchor struct{ original, returned time.Duration }

func auditCueAnchors(t *testing.T, id string, input, output []transcoding.Cue) (starts, ends []auditAnchor) {
	t.Helper()
	// Synthetic text links retained cues even if the writer renumbers them.
	seen := make([]bool, len(input))
	for _, cue := range output {
		index, err := strconv.Atoi(cue.Text)
		if err != nil || index < 0 || index >= len(input) || seen[index] {
			t.Fatalf("track %s: returned cue has an unknown or repeated marker", id)
		}
		seen[index] = true
		original := input[index]
		if cue.Start > 0 || original.Start == 0 {
			starts = append(starts, auditAnchor{original.Start, cue.Start})
		}
		ends = append(ends, auditAnchor{original.End, cue.End})
	}
	sortUnique := func(anchors []auditAnchor) []auditAnchor {
		slices.SortFunc(anchors, func(left, right auditAnchor) int { return cmp.Compare(left.original, right.original) })
		return slices.CompactFunc(anchors, func(left, right auditAnchor) bool { return left.original == right.original })
	}
	return sortUnique(starts), sortUnique(ends)
}

// Map the independently labelled subtitle timestamp through nearby matching
// endpoints in the returned document. Use both endpoint kinds (excluding starts
// clamped to zero) rather than trusting the reported repair parameters. If the
// label lies outside the retained cue span, use its nearest two endpoints.
func auditMappedTime(anchors []auditAnchor, original time.Duration) time.Duration {
	upper, _ := slices.BinarySearchFunc(anchors, original, func(anchor auditAnchor, target time.Duration) int {
		return cmp.Compare(anchor.original, target)
	})
	upper = max(1, min(upper, len(anchors)-1))
	left, right := anchors[upper-1], anchors[upper]
	fraction := float64(original-left.original) / float64(right.original-left.original)
	return left.returned + time.Duration(math.Round(fraction*float64(right.returned-left.returned)))
}

func absAuditTime(value time.Duration) time.Duration { return max(value, -value) }

func readSpeechAudit(t *testing.T) []auditTrack {
	t.Helper()
	data, err := os.ReadFile("testdata/audit_2026_12.txt")
	if err != nil {
		t.Fatalf("read packaged speech audit: %v", err)
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 4<<10), 256<<10)
	if !lines.Scan() || lines.Text() != "# audit-replay v1" {
		t.Fatal("missing packaged speech audit format version")
	}
	var tracks []auditTrack
	var references strings.Builder
	var labelled, originalInSync, controlInSync int
	next := func() []string {
		for lines.Scan() {
			if !strings.HasPrefix(lines.Text(), "#") {
				return strings.Fields(lines.Text())
			}
		}
		return nil
	}
	for header := next(); header != nil; header = next() {
		if len(header) != 4 || header[0] != "T" || (header[3] != "sync" && header[3] != "-") {
			t.Fatal("invalid packaged speech audit track header")
		}
		track := auditTrack{id: header[1], runtime: auditSeconds(t, header[2]), inSync: header[3] == "sync"}
		cueFields := next()
		if len(cueFields) < 2 || cueFields[0] != "C" {
			t.Fatalf("track %s: missing cue timings", track.id)
		}
		var start time.Duration
		for _, pair := range cueFields[1:] {
			delta, length := auditPair(t, pair)
			start += time.Duration(delta) * time.Millisecond
			if start < 0 || start+time.Duration(length)*time.Millisecond < 0 {
				t.Fatalf("track %s: invalid cue timings", track.id)
			}
			track.cues = append(track.cues, transcoding.Cue{
				Number: len(track.cues) + 1, Start: start, End: start + time.Duration(length)*time.Millisecond,
				Text: strconv.Itoa(len(track.cues)),
			})
		}
		var labels int
		inSync := true
		for i := range 8 {
			fields := next()
			if len(fields) < 5 || fields[0] != "W" {
				t.Fatalf("track %s: missing window %d", track.id, i)
			}
			count := auditInt(t, fields[2])
			window := Window{Start: auditSeconds(t, fields[1]), Length: time.Duration(count) * auditSample}
			if count <= 0 || window.Start < 0 || window.Start+window.Length > track.runtime ||
				(i > 0 && window.Start < track.speech.Windows[i-1].Start+track.speech.Windows[i-1].Length) {
				t.Fatalf("track %s window %d: invalid decoded coverage", track.id, i)
			}
			var prevEnd int64
			for _, pair := range fields[5:] {
				from, to := auditPair(t, pair)
				if from < prevEnd || to <= from || to > count {
					t.Fatalf("track %s window %d: invalid packaged interval", track.id, i)
				}
				window.Speech = append(window.Speech, [2]time.Duration{window.Start + time.Duration(from)*auditSample, window.Start + time.Duration(to)*auditSample})
				prevEnd = to
			}
			track.speech.Windows = append(track.speech.Windows, window)
			fmt.Fprintf(&references, "%s\t%d\t%s\t%s\n", track.id, i, fields[3], fields[4])
			var label auditLabel
			if fields[3] != "-" || fields[4] != "-" {
				label = auditLabel{time.Duration(auditInt(t, fields[3])) * time.Second, time.Duration(auditInt(t, fields[4])) * time.Millisecond, true}
				labelled++
				labels++
				inSync = inSync && absAuditTime(label.offset) <= time.Second
			}
			track.labels = append(track.labels, label)
		}
		if track.inSync != (labels >= 3 && inSync) {
			t.Fatalf("track %s: in-sync flag disagrees with the complete reference labels", track.id)
		}
		if track.inSync {
			if strings.HasPrefix(track.id, "p") {
				controlInSync++
			} else {
				originalInSync++
			}
		}
		tracks = append(tracks, track)
	}
	if err := lines.Err(); err != nil {
		t.Fatalf("read packaged speech audit: %v", err)
	}
	const digest = "d761d1fd2226ff2a11214880704dd408740d4dc410ceaa036f504acb0bee813d"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(references.String()))); got != digest {
		t.Fatalf("reference label checksum = %s; want %s", got, digest)
	}
	// The checksum includes manifest order, window index and missing rows, so it
	// also guards against replacing, omitting or duplicating tracks/windows.
	if len(tracks) != 234 || labelled != 1570 || originalInSync != 95 || controlInSync != 45 {
		t.Fatalf("tracks=%d labelled=%d in-sync originals=%d controls=%d; want 234, 1570, 95 and 45",
			len(tracks), labelled, originalInSync, controlInSync)
	}
	t.Logf("reference SHA-256 %s verified: %d/1872 labelled, %d/234 in sync (%d originals, %d controls)",
		digest, labelled, originalInSync+controlInSync, originalInSync, controlInSync)
	return tracks
}

func auditSeconds(t *testing.T, field string) time.Duration {
	t.Helper()
	value, err := time.ParseDuration(field + "s")
	if err != nil {
		t.Fatal("invalid packaged audit timestamp")
	}
	return value
}

func auditPair(t *testing.T, field string) (int64, int64) {
	t.Helper()
	left, right, ok := strings.Cut(field, ",")
	if !ok {
		t.Fatal("invalid packaged audit interval pair")
	}
	return auditInt(t, left), auditInt(t, right)
}

func auditInt(t *testing.T, field string) int64 {
	t.Helper()
	value, err := strconv.ParseInt(field, 10, 64)
	if err != nil {
		t.Fatal("invalid packaged audit integer")
	}
	return value
}
