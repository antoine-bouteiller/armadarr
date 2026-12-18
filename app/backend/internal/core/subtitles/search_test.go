package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

type transport func(*http.Request) (*http.Response, error)

func (roundTrip transport) RoundTrip(r *http.Request) (*http.Response, error) { return roundTrip(r) }

type driver struct {
	candidates          []string
	secondaryCandidates []string
	releases            map[string]string
	bodies              map[string]string
	quota               string
	hook                func()

	mu        sync.Mutex
	queries   []providers.Query
	downloads []string
}

type searchSession struct {
	*driver
	client    *http.Client
	secondary bool
}

func (*driver) Kind() providers.Kind       { return providers.OpenSubtitlesCom }
func (*driver) MinInterval() time.Duration { return 0 }
func (*driver) MediaKinds() []providers.MediaKind {
	return []providers.MediaKind{providers.Movie, providers.Episode}
}

func (stub *driver) Open(_, _ json.RawMessage, client *http.Client) (providers.Session, error) {
	return &searchSession{driver: stub, client: client}, nil
}

type alternativeDriver struct{ *driver }

func (alternativeDriver) Kind() providers.Kind { return providers.Gestdown }

func (stub alternativeDriver) Open(_, _ json.RawMessage, client *http.Client) (providers.Session, error) {
	return &searchSession{driver: stub.driver, client: client, secondary: true}, nil
}

func (*searchSession) Test(context.Context) error { return nil }
func (stub *searchSession) Search(_ context.Context, query providers.Query) ([]providers.Candidate, error) {
	stub.mu.Lock()
	stub.queries = append(stub.queries, query)
	stub.mu.Unlock()
	ids := stub.candidates
	if stub.secondary {
		ids = stub.secondaryCandidates
	}
	var matches []providers.Candidate
	for _, id := range ids {
		release := stub.releases[id]
		if release == "" {
			release = "Release " + id
		}
		matches = append(matches, providers.Candidate{ID: id, Language: query.Language, Forced: query.Forced, HearingImpaired: true, ReleaseName: release})
	}
	return matches, nil
}

func (stub *searchSession) Download(ctx context.Context, c providers.Candidate) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://provider.invalid/"+c.ID, nil)
	if err != nil {
		return nil, err
	}
	response, err := stub.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotAcceptable {
		return nil, &providers.Error{Failure: providers.QuotaExceeded, QuotaReset: time.Now().Add(time.Hour)}
	}
	return io.ReadAll(response.Body)
}

func (suite *fixture) configure(t *testing.T, ids ...string) *driver {
	t.Helper()
	stub := &driver{candidates: ids, bodies: map[string]string{}}
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		id := strings.TrimPrefix(req.URL.Path, "/")
		stub.mu.Lock()
		stub.downloads = append(stub.downloads, id)
		stub.mu.Unlock()
		if stub.hook != nil {
			stub.hook()
		}
		status := http.StatusOK
		if id == stub.quota {
			status = http.StatusNotAcceptable
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(stub.bodies[id]))}, nil
	})}
	suite.providers = providers.New(suite.providerStore, []providers.Driver{stub, alternativeDriver{stub}}, providers.Clients{Direct: client})
	suite.enableProvider(t, providers.OpenSubtitlesCom)
	return stub
}

func (suite *fixture) enableProvider(t *testing.T, kind providers.Kind) providers.Config {
	t.Helper()
	accounts, err := suite.providers.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range accounts {
		if account.Kind != kind {
			continue
		}
		change := providers.Change{Enabled: new(true)}
		if kind == providers.OpenSubtitlesCom {
			change.Settings = &providers.Settings{UseHash: false}
			change.Credentials = &providers.Credentials{APIKey: "fixture-key", Username: "fixture-user", Password: "fixture-password"}
		}
		account, err := suite.providers.Update(t.Context(), account.ID, change)
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	t.Fatalf("missing seeded account for %s", kind)
	return providers.Config{}
}

func (suite *fixture) addSearchAccount(t *testing.T, stub *driver, ids ...string) {
	t.Helper()
	stub.secondaryCandidates = ids
	suite.enableProvider(t, providers.Gestdown)
}

func TestEpisodeSearchRanksPerFileSceneNameOverPackHistory(t *testing.T) {
	suite := newFixture(t)
	show, files := suite.seriesFiles(t, 1)
	file := files[0]
	_, plain, _ := suite.timedVideo(t, file)
	const scene = "Show.S01E01.720p.WEB-DL-GRPNAME"
	const pack = "Show.S01.1080p.BluRay-OTHER"
	suite.exec(t, `UPDATE media_files SET scene_name = $1 WHERE id = $2`, scene, file.ID)
	suite.exec(t, `INSERT INTO history (occurred_at,event,series_id,episode_id,source_title,download_id,data)
		SELECT now(),'imported',series_id,id,$1,'pack','{}' FROM episodes WHERE series_id = $2`, pack, show)
	stub := suite.configure(t, "pack")
	suite.addSearchAccount(t, stub, "per-file")
	stub.releases = map[string]string{"pack": pack, "per-file": "WEB-DL GRPNAME"}
	stub.bodies["pack"], stub.bodies["per-file"] = plain, plain
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].ProviderSubtitleID != "per-file" || !slices.Equal(stub.downloads, []string{"per-file"}) {
		t.Fatalf("episode search: rows = %+v, downloads = %v, err = %v", rows, stub.downloads, err)
	}
}

func TestCardSearchWaitsForScheduledVideoAndCanCancel(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, plain, _ := suite.timedVideo(t, file)
	stub := suite.configure(t, "hit")
	stub.bodies["hit"] = plain
	var waitErr error
	vad.hook = func() error {
		vad.hook = nil
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		_, waitErr = suite.Search(ctx, file.ID)
		return nil
	}
	suite.runJob(t)
	if !errors.Is(waitErr, context.DeadlineExceeded) {
		t.Fatalf("waiting search: %v", waitErr)
	}
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 0 || len(stub.queries) != 1 || stub.queries[0].Interactive {
		t.Fatalf("searches: %+v rows: %+v %v", stub.queries, rows, err)
	}
	suite.count(t, "history WHERE event='subtitle_downloaded'", 1)
}

func TestExhaustedSearchReconcilesCatalogChangedDuringDownload(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	stub := suite.configure(t, "malformed")
	stub.bodies["malformed"] = "not a valid payload"
	stub.hook = func() { suite.sidecar(t, file, "en", "", text) }
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 0 || len(stub.downloads) != 1 {
		t.Fatalf("search: %+v %v %v", rows, err, stub.downloads)
	}
	suite.count(t, "issues WHERE reason='missing_subtitle'", 0)
}

func TestSearchFencesReplacedVideoAndRemovedTitleDuringDownload(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	info, err := os.Stat(file.Path)
	if err != nil {
		t.Fatal(err)
	}
	stub := suite.configure(t, "hit")
	stub.bodies["hit"] = text
	stub.hook = func() { replace(t, file.Path, "other", info.ModTime().UnixNano()) }
	suite.runJob(t)
	suite.count(t, "history", 0)
	suite.count(t, "subtitle_files", 0)
	suite.count(t, "issues WHERE source='subtitles.search'", 1)
	var id int32
	if err := suite.pool.QueryRow(t.Context(), "SELECT movie_id FROM media_files WHERE id=$1", file.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	stub.hook = func() {
		if err := suite.catalog.DeleteTitle(t.Context(), library.MediaMovie, id, filepath.Dir(file.Path)); err != nil {
			t.Fatal(err)
		}
	}
	suite.runJob(t)
	if len(stub.downloads) != 2 {
		t.Fatalf("downloads %v", stub.downloads)
	}
	suite.count(t, "issues", 0)
	suite.count(t, "file_publications", 0)
}

func TestFailedReplacementNeverFallsThroughToTranslation(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "invalid", text)
	suite.sidecar(t, file, "fr", "", text)
	suite.runJob(t)
	suite.exec(t, "UPDATE issues SET first_seen_at=now()-interval '73 hours'")
	var translations int
	suite.google(t, func(*http.Request) int { translations++; return 200 })
	stub := suite.configure(t, "new")
	stub.bodies["new"] = strings.ReplaceAll(text, "Hello", "New")
	suite.rejectCommit(t)
	suite.runJob(t)
	if data, err := os.ReadFile(sub.Path); err != nil || string(data) != text || translations != 0 {
		t.Fatalf("failed commit: %q %v, translations: %d", data, err, translations)
	}
	suite.exec(t, "ALTER TABLE history DROP CONSTRAINT reject_install")
	changed := strings.ReplaceAll(text, "Hello", "Other")
	stub.hook = func() { replace(t, sub.Path, changed, sub.Generation.MTimeNS) }
	suite.runJob(t)
	if data, err := os.ReadFile(sub.Path); err != nil || string(data) != changed || translations != 0 || len(stub.downloads) != 2 {
		t.Fatalf("changed occupant: %q %v, translations: %d downloads: %v", data, err, translations, stub.downloads)
	}
	suite.count(t, "history", 0)
	suite.count(t, "file_publications", 0)
	suite.count(t, "subtitle_files WHERE verdict='invalid'", 1)
	suite.count(t, "issues WHERE params->>'alert'='false'", 1)
}

func TestScheduledSearchInstallsForcedSubtitleWithoutStripping(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	suite.timedVideo(t, file)
	suite.exec(t, "UPDATE movies SET original_language_override='en'")
	suite.sidecar(t, file, "fr", "", text)
	added := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	suite.exec(t, "UPDATE media_files SET added_at=$1 WHERE id=$2", added, file.ID)
	suite.now = func() time.Time { return added.Add(4 * 24 * time.Hour) }

	var translations int
	suite.google(t, func(*http.Request) int { translations++; return 200 })
	stub := suite.configure(t, "signs")
	const annotated = "1\r\n00:00:00,000 --> 00:00:01,000\r\n[SIGN: Exit]\r\n\r\n"
	stub.bodies["signs"] = annotated
	suite.runJob(t)

	var path, verdict string
	var forced, hearingImpaired bool
	err := suite.pool.QueryRow(t.Context(), `SELECT path, verdict, forced, hearing_impaired FROM subtitle_files
		WHERE media_file_id=$1 AND origin='provider' AND provider_subtitle_id='signs'`, file.ID).Scan(&path, &verdict, &forced, &hearingImpaired)
	wantPath := filepath.Join(filepath.Dir(file.Path), "Film.en.forced.srt")
	if err != nil || path != wantPath || verdict != "passed" || !forced || !hearingImpaired {
		t.Fatalf("installed forced subtitle: path=%q verdict=%q forced=%t hearing_impaired=%t err=%v", path, verdict, forced, hearingImpaired, err)
	}
	if body, err := fs.ReadFile(os.DirFS(filepath.Dir(file.Path)), "Film.en.forced.srt"); err != nil || string(body) != annotated {
		t.Fatalf("installed bytes: %q, %v", body, err)
	}
	if !slices.Equal(stub.downloads, []string{"signs"}) || translations != 0 {
		t.Fatalf("downloads %v, translation calls %d", stub.downloads, translations)
	}
	suite.count(t, "history WHERE event='subtitle_downloaded'", 1)
	suite.count(t, "issues", 0)
}

func TestForcedExpiryFencesBothInstallAndBlocklist(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, full, _ := suite.timedVideo(t, file)
	added := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	suite.exec(t, "UPDATE media_files SET added_at=$1", added)
	suite.exec(t, "UPDATE movies SET original_language_override='en'")
	expires := added.Add(7 * 24 * time.Hour)
	var now time.Time
	suite.now = func() time.Time { return now }
	stub := suite.configure(t, "candidate")
	stub.hook = func() { now = expires }
	for _, body := range []string{text, full} {
		now = expires.Add(-time.Second)
		stub.bodies["candidate"] = body
		if _, err := suite.Search(t.Context(), file.ID); !errors.Is(err, library.ErrFailedPrecondition) {
			t.Fatalf("expired result: %v", err)
		}
		suite.count(t, "subtitle_blocklist", 0)
		suite.count(t, "subtitle_files", 0)
		suite.count(t, "history", 0)
		suite.count(t, "issues", 0)
	}
	if len(stub.downloads) != 2 || !stub.queries[0].Forced || vad.calls != 0 {
		t.Fatalf("downloads: %v queries %+v detector %d", stub.downloads, stub.queries, vad.calls)
	}
}

func TestSearchKeepsBestRepairedInconclusiveAtBudgetUntilAccepted(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	_, plain, drift := suite.timedVideo(t, file)
	stub := suite.configure(t, "first", "second", "third", "good")
	stub.bodies["first"] = drift
	stub.bodies["second"] = strings.ReplaceAll(drift, "Speech", "Other")
	stub.bodies["third"] = stub.bodies["second"]
	stub.bodies["good"] = plain
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].ProviderSubtitleID != "first" || rows[0].Generation == nil || rows[0].Verdict != "inconclusive" || len(stub.downloads) != 3 {
		t.Fatalf("downloads %v, rows %+v, %v", stub.downloads, rows, err)
	}
	if body, err := os.ReadFile(rows[0].Path); err != nil || string(body) != plain {
		t.Fatalf("expected repaired first track: %v", err)
	}
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Params["reason"] != "drift" || issues[0].Subject != rows[0].Path {
		t.Fatalf("unverified: %+v", issues)
	}
	if err := suite.Review(t.Context(), rows[0].ID, *rows[0].Generation, true); err != nil {
		t.Fatal(err)
	}
	suite.count(t, "subtitle_files WHERE verdict='passed'", 1)
	suite.count(t, "subtitle_blocklist", 0)
	suite.count(t, "history", 1)
	suite.count(t, "issues", 0)
}

func TestEmptyStrippedCandidateIsInvalidEvenWhenRuntimeProbeFails(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	old := suite.sidecar(t, file, "en", "invalid", text)
	stub := suite.configure(t, "annotations", "bad wire", "unknown", "extra")
	stub.bodies["annotations"] = strings.ReplaceAll(text, "Hello", "[wind]")
	stub.bodies["bad wire"] = "malformed"
	stub.bodies["unknown"] = strings.ReplaceAll(text, "Hello", "JOHN: Hello")
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].ProviderSubtitleID != "unknown" || rows[0].Verdict != "" || len(stub.downloads) != 3 {
		t.Fatalf("check error result: %+v, %v, downloads %v", rows, err, stub.downloads)
	}
	if data, err := os.ReadFile(old.Path); err != nil || string(data) != text {
		t.Fatalf("expected stripped unrepaired bytes: %q %v", data, err)
	}
	suite.count(t, "subtitle_blocklist WHERE provider_subtitle_id='annotations'", 1)
	suite.count(t, "subtitle_files WHERE verdict IS NULL", 1)
	suite.count(t, "issues WHERE source='subtitles.check'", 0)
}

func TestSearchBlocksOnceSkipsDuplicateAndPublishesFirstPass(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, plain, drift := suite.timedVideo(t, file)
	old := suite.sidecar(t, file, "en", "invalid", text)
	stub := suite.configure(t, "bad", "bad", "drift", "good", "extra")
	stub.bodies["bad"] = text
	stub.bodies["drift"] = drift
	stub.bodies["extra"] = plain
	cues, err := transcoding.ParseSRT([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	for index := range cues {
		cues[index].Start += time.Second
		cues[index].End += time.Second
		cues[index].Text = "JOHN: Speech [wind]"
	}
	stub.bodies["good"] = string(transcoding.FormatSRT(cues))
	rows, err := suite.Search(t.Context(), file.ID)
	if err != nil || len(rows) != 1 || rows[0].Origin != "provider" || rows[0].Verdict != "passed" || rows[0].HearingImpaired || rows[0].ProviderSubtitleID != "good" || rows[0].Generation == nil {
		t.Fatalf("installed: %+v %v", rows, err)
	}
	if len(stub.queries) != 1 || !slices.Equal(stub.downloads, []string{"bad", "drift", "good"}) || vad.calls != 1 {
		t.Fatalf("queries: %+v downloads: %v detector: %d", stub.queries, stub.downloads, vad.calls)
	}
	for _, query := range stub.queries {
		if !query.Interactive || query.TMDBID != 600 {
			t.Fatalf("unexpected account query: %+v", query)
		}
	}
	if data, err := os.ReadFile(old.Path); err != nil || string(data) != plain {
		t.Fatalf("expected stripped and repaired passing bytes: read error %v", err)
	}
	suite.count(t, `history WHERE event='subtitle_downloaded' AND source_title='Release good'`, 1)
	suite.count(t, `history WHERE event='subtitle_blocklisted' AND data::jsonb->>'reason'='forced_shape'`, 1)
	suite.count(t, "subtitle_blocklist", 1)
	suite.count(t, "subtitle_files WHERE verdict='passed'", 1)
	if issues := suite.stored(t); len(issues) != 0 {
		t.Fatalf("after installation: %+v", issues)
	}
}
