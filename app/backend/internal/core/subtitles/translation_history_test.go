package subtitles

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestDueSearchPublishesProviderHitBeforeUsingTranslation(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	_, good, _ := suite.timedVideo(t, video)
	suite.sidecar(t, video, "fr", "", text)
	suite.runJob(t)
	issue := suite.missingIssue(t, video)
	suite.now = func() time.Time { return issue.FirstSeenAt.Add(72 * time.Hour) }
	stub := suite.configure(t, "hit")
	stub.bodies["hit"] = good
	suite.google(t, func(*http.Request) int {
		t.Fatal("a due want with a provider hit reached the translation engine")
		return http.StatusOK
	})
	suite.runJob(t)
	if !slices.Equal(stub.downloads, []string{"hit"}) {
		t.Fatalf("provider downloads = %v; want [hit]", stub.downloads)
	}
	suite.count(t, `subtitle_files WHERE origin='provider' AND language='en' AND verdict='passed'`, 1)
	suite.count(t, `history WHERE event='subtitle_downloaded'`, 1)
	suite.count(t, `history WHERE event='subtitle_translated'`, 0)
	suite.count(t, `issues`, 0)
}

func TestTranslationHistorySurvivesRenameAndRestartButAllowsNewTargetAndVideo(t *testing.T) {
	suite := newFixture(t)
	ctx := t.Context()
	video := suite.movie(t, 600)
	source := suite.sidecar(t, video, "fr", "", text)
	suite.ageMissingWants(t)
	var targets []string
	wantTarget := "en"
	suite.google(t, func(req *http.Request) int {
		target := req.URL.Query().Get("tl")
		expectGoogleWeb(t, req, "fr", wantTarget, "Hello")
		targets = append(targets, target)
		if target == "de" {
			issue := suite.missingIssueFor(t, video, "de")
			if issue.Params["alert"] != "false" {
				t.Fatalf("new target did not start without an alert: %+v", issue)
			}
		}
		return http.StatusOK
	})
	suite.runJob(t)
	var subtitleID int32
	if err := suite.pool.QueryRow(ctx, `SELECT id FROM subtitle_files WHERE origin='translated'`).Scan(&subtitleID); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(translatedPath(video, "en"))
	if err != nil {
		t.Fatal(err)
	}
	if err := suite.Delete(ctx, subtitleID, library.IdentifyFile(info)); err != nil {
		t.Fatal(err)
	}

	oldPath := video.Path
	video.Path = filepath.Join(filepath.Dir(oldPath), "Renamed.mkv")
	if err := os.Rename(oldPath, video.Path); err != nil {
		t.Fatal(err)
	}
	movedSource := translatedPath(video, "fr")
	if err := os.Rename(source.Path, movedSource); err != nil {
		t.Fatal(err)
	}
	suite.exec(t, `UPDATE media_files SET path=$1 WHERE id=$2`, video.Path, video.ID)
	suite.exec(t, `UPDATE subtitle_files SET path=$1 WHERE id=$2`, movedSource, source.ID)
	suite.Service = New(suite.pool, library.New(library.NewStore(suite.pool), library.Dependencies{}), suite.providers, suite.settings, suite.client, nil)
	suite.ageMissingWants(t)
	suite.runJob(t)
	alert := suite.missingIssue(t, video)
	if !slices.Equal(targets, []string{"en"}) || alert.Params["alert"] != "true" {
		t.Fatalf("renamed video retried a prior successful target: requests %v, issue %+v", targets, alert)
	}

	if err := suite.catalog.UpdateLanguages(ctx, library.Languages{Native: "en", Foreign: "de"}); err != nil {
		t.Fatal(err)
	}
	wantTarget = "de"
	suite.ageMissingWants(t)
	suite.runJob(t)
	if !slices.Equal(targets, []string{"en", "de"}) {
		t.Fatalf("the same video did not translate a new target: %v", targets)
	}
	suite.count(t, `issues WHERE params->>'language'='en' AND params->>'alert'='true'`, 1)
	suite.count(t, `issues`, 1)

	suite.exec(t, `DELETE FROM media_files WHERE id=$1`, video.ID)
	info = writeFile(t, video.Path, "replacement video")
	replacement := library.MediaFile{Path: video.Path, ID: suite.insert(t, `INSERT INTO media_files(movie_id,path,size_bytes,modified_at,quality,quality_revision,media_info,added_at)
		SELECT id,$1,$2,$3,'Unknown',1,'{}',now() FROM movies WHERE tmdb_id=600`, video.Path, info.Size(), info.ModTime())}
	suite.sidecar(t, replacement, "fr", "", text)
	if err := suite.catalog.UpdateLanguages(ctx, library.Languages{Native: "en", Foreign: "en"}); err != nil {
		t.Fatal(err)
	}
	wantTarget = "en"
	suite.ageMissingWants(t)
	suite.runJob(t)
	if !slices.Equal(targets, []string{"en", "de", "en"}) {
		t.Fatalf("the replacement video did not translate the old target: %v", targets)
	}
	suite.count(t, `issues`, 0)

	type event struct {
		MediaID  int32
		Language string
		Path     string
	}
	rows, err := suite.pool.Query(ctx, `SELECT (data::jsonb->>'media_file_id')::int, data::jsonb->>'language', data::jsonb->>'source_path'
		FROM history WHERE event='subtitle_translated' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var events []event
	for rows.Next() {
		var item event
		if err := rows.Scan(&item.MediaID, &item.Language, &item.Path); err != nil {
			t.Fatal(err)
		}
		events = append(events, item)
	}
	want := []event{{video.ID, "en", source.Path}, {video.ID, "de", movedSource}, {replacement.ID, "en", movedSource}}
	if err := rows.Err(); err != nil || !slices.Equal(events, want) {
		t.Fatalf("translation events = %+v, %v; want %+v", events, err, want)
	}
}
