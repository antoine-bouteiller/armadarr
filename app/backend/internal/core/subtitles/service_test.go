package subtitles

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/providers"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/translate"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/database/dbtest"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/secrets"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type fixture struct {
	*Service
	root              library.RootFolder
	profile           int32
	providerStore     *providers.Store
	translationStore  *settings.TranslationStore
	translationClient *http.Client
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool, err := database.Open(t.Context(), dbtest.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cipher, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	catalog := library.New(library.NewStore(pool), library.Dependencies{})
	root, err := catalog.AddRootFolder(t.Context(), library.MediaMovie, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	providerStore := providers.NewStore(pool, cipher)
	accounts := providers.New(providerStore, nil, providers.Clients{})
	translationStore := settings.NewTranslationStore(pool, cipher)
	service := New(pool, catalog, accounts, translate.NewProviders(pool, translationStore, nil), nil)
	suite := &fixture{Service: service, root: root, providerStore: providerStore, translationStore: translationStore}
	suite.profile = suite.insert(t, `INSERT INTO quality_profiles(media_kind,name,upgrade_allowed,items,cutoff,min_format_score,cutoff_format_score,min_upgrade_format_score,trash_id) VALUES ('movie','Movies',false,'[]','',0,0,0,'movies')`)
	return suite
}

func (suite *fixture) insert(t *testing.T, query string, args ...any) int32 {
	t.Helper()
	var id int32
	if err := suite.pool.QueryRow(t.Context(), query+` RETURNING id`, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (suite *fixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := suite.pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (suite *fixture) movie(t *testing.T, tmdb int32) library.MediaFile {
	t.Helper()
	dir := filepath.Join(suite.root.Path, fmt.Sprintf("Movie %d", tmdb))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	movieID := suite.insert(t, `INSERT INTO movies(tmdb_id,title,clean_title,overview,original_language,metadata_language,path,minimum_availability,quality_profile_id,added_at,year) VALUES ($1,'Film','film','','ja','en',$2,'released',$3,now(),2004)`, tmdb, dir, suite.profile)
	path := filepath.Join(dir, "Film.mkv")
	info := writeFile(t, path, "video")
	id := suite.insert(t, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at,transcode_pending) VALUES ($1,$2,$3,$4,'Unknown',1,'{}',now(),false)`, movieID, path, info.Size(), info.ModTime())
	return library.MediaFile{ID: id, Path: path}
}

func writeFile(t *testing.T, path, body string) os.FileInfo {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil { //nolint:gosec // Paths belong to the fixture's temporary library.
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func (suite *fixture) runJob(t *testing.T) {
	t.Helper()
	if err := suite.run(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}

func (suite *fixture) stored(t *testing.T) []tasks.StoredIssue {
	t.Helper()
	issues, err := suite.issues.ListIssues(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	return issues
}

func TestReconciliationDoesNotReuseAReasonFromAnotherVideo(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "inconclusive", text)
	suite.exec(t, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at)
 SELECT 'subtitles.check','movie/'||movie_id,$1,'unverified_subtitle',
 '{"language":"en","media_file_id":"99","tmdb_id":"600","reason":"drift"}',now() FROM media_files`, sub.Path)
	suite.runJob(t)
	issues := suite.stored(t)
	if len(issues) != 1 || issues[0].Params["media_file_id"] != decimal(file.ID) {
		t.Fatalf("current issue: %+v", issues)
	}
	if reason, ok := issues[0].Params["reason"]; !ok || reason != "" {
		t.Fatalf("wanted explicit unknown reason: %+v", issues[0].Params)
	}
}

func TestScheduledMissingPreservesUndecidedAndRetiresOrphans(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.ageMissingWants(t)
	suite.runJob(t)
	issues := suite.stored(t)
	if len(issues) != 1 || issues[0].Subject != sidecarPath(video.Path, Want{Language: "en"}) || !maps.Equal(issues[0].Params, map[string]string{"tmdb_id": "600", "media_file_id": decimal(video.ID), "language": "en"}) {
		t.Fatalf("missing: %+v", issues)
	}
	first := issues[0]
	suite.exec(t, `UPDATE media_files SET media_info=NULL`)
	suite.runJob(t)
	if issues = suite.stored(t); len(issues) != 1 || issues[0].ID != first.ID || !issues[0].FirstSeenAt.Equal(first.FirstSeenAt) {
		t.Fatalf("undecided: %+v", issues)
	}
	suite.exec(t, `DELETE FROM movies`)
	suite.exec(t, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at) VALUES ('subtitles.check',$1,'sidecar','unverified_subtitle','{}',now()), ('subtitles.search','run','job','missing_subtitle','{}',now())`, first.Scope)
	suite.runJob(t)
	if issues = suite.stored(t); len(issues) != 1 || issues[0].Scope != "run" {
		t.Fatalf("after interrupted removal: %+v", issues)
	}
}

func TestForeignVideoReportsEachMissingFullSubtitleSeparately(t *testing.T) {
	suite := newFixture(t)
	if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "fr", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	video := suite.movie(t, 600)
	suite.ageMissingWants(t)
	suite.runJob(t)
	subjects := func() []string {
		var got []string
		for _, issue := range suite.stored(t) {
			if issue.Source == searchSource && issue.Params["language"] != "" && issue.Subject == sidecarPath(video.Path, Want{Language: issue.Params["language"]}) {
				got = append(got, issue.Params["language"])
			}
		}
		slices.Sort(got)
		return got
	}
	if got := subjects(); !slices.Equal(got, []string{"en", "fr"}) {
		t.Fatalf("missing languages = %v; want [en fr]: %+v", got, suite.stored(t))
	}
	french := suite.missingIssueFor(t, video, "fr")
	suite.sidecar(t, video, "en", "inconclusive", text)
	suite.runJob(t)
	if got := subjects(); !slices.Equal(got, []string{"fr"}) {
		t.Fatalf("missing languages after en = %v; want [fr]", got)
	}
	if after := suite.missingIssueFor(t, video, "fr"); after.ID != french.ID || !after.FirstSeenAt.Equal(french.FirstSeenAt) {
		t.Fatalf("fr issue changed: %+v -> %+v", french, after)
	}
	suite.count(t, `issues WHERE source='subtitles.check' AND reason='unverified_subtitle'`, 1)
}

func TestPendingTranscodeHoldsSearchAndKeepsTheOpenIssue(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.ageMissingWants(t)
	suite.runJob(t)
	opened := suite.missingIssue(t, video)
	suite.exec(t, `UPDATE media_files SET transcode_pending=true WHERE id=$1`, video.ID)
	stub := suite.configure(t, "hit")
	suite.runJob(t)
	if _, err := suite.Search(t.Context(), video.ID); err != nil {
		t.Fatal(err)
	}
	if len(stub.queries) != 0 {
		t.Fatalf("pending file queried providers: %+v", stub.queries)
	}
	if issue := suite.missingIssue(t, video); issue.ID != opened.ID || !issue.FirstSeenAt.Equal(opened.FirstSeenAt) {
		t.Fatalf("pending file changed its issue: %+v -> %+v", opened, issue)
	}
	suite.countMissing(t, 0)
}
