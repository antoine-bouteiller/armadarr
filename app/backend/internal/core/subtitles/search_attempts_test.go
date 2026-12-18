package subtitles

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

func TestSearchStopsOnCheckErrorAndInstallsUnrepairedBytes(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, plain, drift := suite.timedVideo(t, file)
	vad.hook = func() error { return errors.New("detector unavailable") }
	stub := suite.configure(t, "sparse", "unchecked", "otherwise-passing")
	stub.bodies["sparse"] = text
	stub.bodies["unchecked"] = strings.ReplaceAll(drift, "Speech", "JOHN: Speech [wind]")
	stub.bodies["otherwise-passing"] = plain

	rows, err := suite.Search(t.Context(), file.ID)
	if !slices.Equal(stub.downloads, []string{"sparse", "unchecked"}) || vad.calls != 1 {
		t.Fatalf("check error should end search: downloads %v, detector calls %d", stub.downloads, vad.calls)
	}
	if err != nil || len(rows) != 1 || rows[0].Origin != "provider" || rows[0].ProviderSubtitleID != "unchecked" || rows[0].Verdict != "" {
		t.Fatalf("check error should install without a verdict: rows %d, error %v", len(rows), err)
	}
	if body, err := os.ReadFile(rows[0].Path); err != nil || string(body) != drift {
		t.Fatalf("expected stripped but unrepaired bytes, read error %v", err)
	}
	suite.count(t, `subtitle_provider_calls WHERE kind='download' AND failure IS NULL`, 2)
	suite.count(t, `subtitle_files WHERE origin='provider' AND provider_subtitle_id='unchecked' AND verdict IS NULL`, 1)
	suite.count(t, `subtitle_blocklist WHERE provider_subtitle_id='sparse'`, 1)
	suite.count(t, `subtitle_blocklist`, 1)
	suite.count(t, `history WHERE event='subtitle_downloaded' AND source_title='Release unchecked'`, 1)
	suite.count(t, `issues`, 0)
}

func TestRejectingSearchFallbackAllowsNextRankedPass(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	_, plain, drift := suite.timedVideo(t, file)
	stub := suite.configure(t, "first", "flat-one", "flat-two", "pass")
	stub.bodies["first"] = drift
	// Constant coverage meets shape but gives timing no speech transitions to align.
	var cues []transcoding.Cue
	for start := time.Duration(0); start < 20*time.Minute; start += 2 * time.Second {
		cues = append(cues, transcoding.Cue{Number: len(cues) + 1, Start: start, End: start + 2*time.Second, Text: "Other"})
	}
	stub.bodies["flat-one"] = string(transcoding.FormatSRT(cues))
	stub.bodies["flat-two"] = stub.bodies["flat-one"]
	stub.bodies["pass"] = plain

	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].ProviderSubtitleID != "first" || rows[0].Verdict != "inconclusive" || rows[0].Generation == nil {
		t.Fatalf("initial search did not install the highest-ranked inconclusive: rows %d, error %v", len(rows), err)
	}
	first := rows[0]
	if err := suite.Review(t.Context(), first.ID, *first.Generation, false); err != nil {
		t.Fatal(err)
	}
	if body, err := os.ReadFile(first.Path); err != nil || string(body) != plain {
		t.Fatalf("rejected sidecar's repaired bytes must stay on disk, read error %v", err)
	}
	suite.count(t, `subtitle_files WHERE verdict='invalid' AND provider_subtitle_id='first'`, 1)
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Reason != "missing_subtitle" || issues[0].Subject != sidecarPath(file.Path, Want{Language: "en"}) {
		t.Fatalf("reject should reopen the missing want: %+v", issues)
	}

	rows, err = suite.Search(t.Context(), file.ID)
	want := []string{"first", "flat-one", "flat-two", "flat-one", "flat-two", "pass"}
	if !slices.Equal(stub.downloads, want) {
		t.Fatalf("expected retry to skip rejected key: got %v, want %v", stub.downloads, want)
	}
	if err != nil || len(rows) != 1 || rows[0].ID != first.ID || rows[0].Path != first.Path || rows[0].ProviderSubtitleID != "pass" || rows[0].Verdict != "passed" {
		t.Fatalf("retry did not publish the passing replacement: rows %d, error %v", len(rows), err)
	}
	suite.count(t, `subtitle_blocklist WHERE provider='opensubtitlescom' AND provider_subtitle_id='first'`, 1)
	suite.count(t, `subtitle_blocklist`, 1)
	suite.count(t, `history WHERE event='subtitle_blocklisted' AND data::jsonb->>'reason'='rejected'`, 1)
	suite.count(t, `history WHERE event='subtitle_downloaded'`, 2)
	suite.count(t, `issues`, 0)
}

func TestSearchCountsQuotaDiscoveryButNotSkippedDownloads(t *testing.T) {
	suite := newFixture(t)
	_, files := suite.seriesFiles(t, 1)
	file := files[0]
	vad, plain, _ := suite.timedVideo(t, file)
	stub := suite.configure(t, "exhausted", "skipped-under-quota")
	suite.addSearchAccount(t, stub, "invalid-one", "invalid-two", "otherwise-passing")
	stub.quota = "exhausted"
	stub.bodies["skipped-under-quota"] = plain
	stub.bodies["invalid-one"] = text
	stub.bodies["invalid-two"] = text
	stub.bodies["otherwise-passing"] = plain

	rows, err := suite.Search(t.Context(), file.ID)
	if !slices.Equal(stub.downloads, []string{"exhausted", "invalid-one", "invalid-two"}) || vad.calls != 0 {
		t.Fatalf("quota discovery should spend one attempt, the quota skip none: downloads %v, detector calls %d", stub.downloads, vad.calls)
	}
	if err != nil || len(rows) != 0 {
		t.Fatalf("search exhausted budget: installed %d, error %v", len(rows), err)
	}
	assertNoSearchSidecar(t, file)
	suite.count(t, `subtitle_provider_calls WHERE kind='download'`, 3)
	suite.count(t, `subtitle_provider_calls c JOIN subtitle_providers p ON p.id=c.subtitle_provider_id WHERE c.kind='download' AND p.kind='opensubtitlescom' AND c.failure='quota_exceeded'`, 1)
	suite.count(t, `subtitle_provider_calls c JOIN subtitle_providers p ON p.id=c.subtitle_provider_id WHERE c.kind='download' AND p.kind='gestdown' AND c.failure IS NULL`, 2)
	suite.count(t, `subtitle_blocklist WHERE provider_subtitle_id IN ('invalid-one','invalid-two')`, 2)
	suite.count(t, `subtitle_blocklist`, 2)
	suite.count(t, `history WHERE event='subtitle_blocklisted'`, 2)
	suite.count(t, `history WHERE event='subtitle_downloaded'`, 0)
	suite.count(t, `subtitle_files`, 0)
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Reason != "missing_subtitle" || issues[0].Subject != sidecarPath(file.Path, Want{Language: "en"}) || issues[0].Params["alert"] != "false" {
		t.Fatalf("missing subtitle should remain open without alert: %+v", issues)
	}
}
