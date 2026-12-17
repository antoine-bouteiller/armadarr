package subtitles

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/check"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

type detector struct {
	calls     int
	intervals [][][2]time.Duration
	hook      func() error
}

func (stub *detector) Detect(_ context.Context, paths []string) ([][][2]time.Duration, error) {
	stub.calls++
	if stub.hook != nil {
		if err := stub.hook(); err != nil {
			return nil, err
		}
	}
	if len(paths) != len(stub.intervals) {
		return nil, errors.New("missing generated audio windows")
	}
	return stub.intervals, nil
}

func (suite *fixture) timedVideo(t *testing.T, file library.MediaFile) (*detector, string, string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "color=size=16x16:rate=1:duration=1200", "-f", "lavfi", "-i", "anullsrc=r=16000:cl=mono:d=1200", "-c:v", "mpeg4", "-c:a", "flac", file.Path) //nolint:gosec // Generate local test media in the fixture directory.
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate video: %s: %v", output, err)
	}
	info, err := os.Stat(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	suite.exec(t, `UPDATE media_files SET size_bytes=$1,modified_at=$2,media_info='{"tracks":[{"index":1,"kind":"audio","language":"jpn"}]}' WHERE id=$3`, info.Size(), info.ModTime(), file.ID)
	vad := &detector{intervals: make([][][2]time.Duration, 8)}
	suite.detector = vad
	var cues, drift []transcoding.Cue
	state := uint32(7)
	for second := range 1200 {
		state = state*1664525 + 1013904223
		if state>>31 == 0 && second != 1199 {
			continue
		}
		start := time.Duration(second) * time.Second
		cue := transcoding.Cue{Number: len(cues) + 1, Start: start, End: start + time.Second, Text: "Speech"}
		cues = append(cues, cue)
		cue.Start = (cue.Start * 10425 / 10000).Round(time.Millisecond)
		cue.End = (cue.End * 10425 / 10000).Round(time.Millisecond)
		drift = append(drift, cue)
		for i := range vad.intervals {
			offset := start - time.Duration(72+144*i)*time.Second
			if offset >= 0 && offset < 40*time.Second {
				vad.intervals[i] = append(vad.intervals[i], [2]time.Duration{offset, offset + time.Second})
			}
		}
	}
	return vad, string(transcoding.FormatSRT(cues)), string(transcoding.FormatSRT(drift))
}

func TestCheckRejectsChangedInputs(t *testing.T) {
	for _, change := range []string{"same-stat in-place edit", "same-stat sidecar swap", "same-stat video swap", "language override", "canceled"} {
		t.Run(change, func(t *testing.T) {
			suite := newFixture(t)
			file := suite.movie(t, 600)
			vad, plain, drift := suite.timedVideo(t, file)
			body := drift
			if change == "language override" || change == "same-stat video swap" {
				// Exercise the verdict-only path as well as the repair journal.
				body = plain
			}
			sub := suite.sidecar(t, file, "en", "inconclusive", body)
			suite.runJob(t)
			issues := suite.stored(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wantErr := library.ErrFailedPrecondition
			if change == "canceled" {
				wantErr = context.Canceled
			}
			videoIdentity, sidecarIdentity := diskIdentity(t, file.Path), *sub.Generation
			vad.hook = func() error {
				switch change {
				case "same-stat in-place edit":
					body = strings.Replace(body, "Speech", "Edited", 1)
					writeFile(t, sub.Path, body)
					stamp := time.Unix(0, sub.Generation.MTimeNS)
					return os.Chtimes(sub.Path, stamp, stamp)
				case "same-stat sidecar swap":
					sidecarIdentity = replaceSameStat(t, sub.Path, body)
				case "same-stat video swap":
					data, err := os.ReadFile(file.Path)
					if err != nil {
						return err
					}
					videoIdentity = replaceSameStat(t, file.Path, string(data))
				case "language override":
					suite.exec(t, `UPDATE movies SET original_language_override='fr'`)
				case "canceled":
					cancel()
				}
				return nil
			}
			if _, err := suite.Check(ctx, sub.ID); !errors.Is(err, wantErr) || vad.calls != 1 {
				t.Fatalf("check returned %v after %d detector batches, want %v after one batch", err, vad.calls, wantErr)
			}
			if data, err := os.ReadFile(sub.Path); err != nil || string(data) != body {
				t.Fatalf("sidecar bytes changed: %v", err)
			}
			if diskIdentity(t, file.Path) != videoIdentity || diskIdentity(t, sub.Path) != sidecarIdentity {
				t.Fatal("check changed an input's disk identity")
			}
			suite.assertSidecarCatalogState(t, sub.ID, *sub.Generation, "inconclusive")
			suite.count(t, "history", 0)
			suite.count(t, "file_publications", 0)
			if after := suite.stored(t); !reflect.DeepEqual(after, issues) {
				t.Fatalf("stale check changed issues: before %+v, after %+v", issues, after)
			}
		})
	}
}

func TestCheckRestoresOriginalAfterRepairCommitFails(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	_, _, drift := suite.timedVideo(t, file)
	sub := suite.sidecar(t, file, "en", "passed", drift)
	suite.rejectCommit(t)

	_, err := suite.Check(t.Context(), sub.ID)
	var commitErr *pgconn.PgError
	if !errors.As(err, &commitErr) || commitErr.ConstraintName != "reject_install" {
		t.Fatalf("expected PostgreSQL to reject the repair at commit: %v", err)
	}
	if data, readErr := os.ReadFile(sub.Path); readErr != nil || string(data) != drift || diskIdentity(t, sub.Path) != *sub.Generation {
		t.Fatalf("repair rollback did not restore the original sidecar: %v", readErr)
	}
	suite.assertSidecarCatalogState(t, sub.ID, *sub.Generation, "passed")
	suite.count(t, "history", 0)
	suite.count(t, "file_publications", 0)
	suite.count(t, "issues", 0)
}

func TestCheckRepairsOnceAndChecksPersistedBytesAgain(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, plain, drift := suite.timedVideo(t, file)
	sub := suite.sidecar(t, file, "en", "", drift)
	ctx := t.Context()
	result, err := suite.Check(ctx, sub.ID)
	if err != nil || result.Verdict != check.Inconclusive || result.Reason != "drift" || result.Repair == nil {
		t.Fatalf("first check: %s/%s %v", result.Verdict, result.Reason, err)
	}
	if body, err := os.ReadFile(sub.Path); err != nil || !bytes.Equal(body, result.SRT) || string(body) != plain {
		t.Fatalf("wrong repaired bytes: %v", err)
	}
	repaired := diskIdentity(t, sub.Path)
	if repaired.Inode == sub.Generation.Inode {
		t.Fatal("repair did not install a new file")
	}
	suite.assertSidecarCatalogState(t, sub.ID, repaired, "inconclusive")
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Params["reason"] != "drift" {
		t.Fatalf("repair issues: %+v", issues)
	}
	failure := errors.New("detect failed")
	vad.hook = func() error { return failure }
	if _, err := suite.Check(ctx, sub.ID); !errors.Is(err, failure) {
		t.Fatalf("detector failure: %v", err)
	}
	suite.assertSidecarCatalogState(t, sub.ID, repaired, "inconclusive")
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Params["reason"] != "drift" {
		t.Fatalf("failed validation: %+v", issues)
	}
	vad.hook = nil
	result, err = suite.Check(ctx, sub.ID)
	if err != nil || result.Verdict != check.Passed || result.Reason != "" || result.Repair != nil || string(result.SRT) != plain {
		t.Fatalf("second check: %s/%s %v", result.Verdict, result.Reason, err)
	}
	if body, readErr := os.ReadFile(sub.Path); readErr != nil || string(body) != plain || diskIdentity(t, sub.Path) != repaired {
		t.Fatalf("verdict-only check changed the repaired sidecar: %v", readErr)
	}
	suite.count(t, `history WHERE event='subtitle_repaired'`, 1)
	suite.assertSidecarCatalogState(t, sub.ID, repaired, "passed")
	if issues := suite.stored(t); len(issues) != 0 {
		t.Fatalf("after pass: %+v", issues)
	}
}
