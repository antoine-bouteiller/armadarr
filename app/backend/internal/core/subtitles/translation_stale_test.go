package subtitles

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestTranslationCannotPublishAfterItsSourceOrIssueChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *fixture, library.MediaFile, library.SubtitleFile)
	}{
		{"same bytes on a different inode", func(t *testing.T, _ *fixture, _ library.MediaFile, source library.SubtitleFile) {
			replace(t, source.Path, text, source.Generation.MTimeNS)
		}},
		{"unchanged source marked invalid", func(t *testing.T, suite *fixture, _ library.MediaFile, source library.SubtitleFile) {
			suite.exec(t, `UPDATE subtitle_files SET verdict='invalid' WHERE id=$1`, source.ID)
		}},
		{"issue opened for the want", func(t *testing.T, suite *fixture, video library.MediaFile, _ library.SubtitleFile) {
			suite.exec(t, `INSERT INTO issues(source,scope,subject,reason,params,first_seen_at)
 SELECT 'subtitles.search','movie/'||movie_id,$1,'missing_subtitle',jsonb_build_object('language','en','media_file_id',id::text,'tmdb_id','600'),now() FROM media_files WHERE id=$2`,
				sidecarPath(video.Path, Want{Language: "en"}), video.ID)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suite := newFixture(t)
			video := suite.movie(t, 600)
			source := suite.sidecar(t, video, "fr", "passed", text)
			suite.ageMissingWants(t)
			var changed []tasks.StoredIssue
			requests := 0
			suite.google(t, func(req *http.Request) int {
				requests++
				if requests != 1 {
					t.Fatal("unexpected request after changing translation inputs")
				}
				expectGoogleWeb(t, req, "fr", "en", "Hello")
				tc.change(t, suite, video, source)
				changed = suite.stored(t)
				return http.StatusOK
			})
			suite.runJob(t)
			if requests != 1 {
				t.Fatalf("requests = %d; want 1", requests)
			}
			suite.noTranslation(t, video, "en")
			if after := suite.stored(t); !reflect.DeepEqual(after, changed) {
				t.Fatalf("stale translation changed issues: changed %+v; after %+v", changed, after)
			}
		})
	}
}

func TestTranslationCannotPublishAfterTargetChanges(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.sidecar(t, video, "fr", "", text)
	suite.ageMissingWants(t)
	calls := 0
	suite.google(t, func(req *http.Request) int {
		calls++
		if calls == 1 {
			expectGoogleWeb(t, req, "fr", "en", "Hello")
			if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "de", Foreign: "de"}); err != nil {
				t.Fatal(err)
			}
		} else {
			expectGoogleWeb(t, req, "fr", "de", "Hello")
			suite.count(t, "issues", 0)
		}
		return http.StatusOK
	})
	suite.runJob(t)
	if calls != 1 {
		t.Fatalf("first run requests = %d; want 1", calls)
	}
	suite.noTranslation(t, video, "en")
	suite.ageMissingWants(t)
	suite.runJob(t)
	if calls != 2 {
		t.Fatalf("both runs requests = %d; want 2", calls)
	}
	suite.count(t, `history WHERE event='subtitle_translated' AND data::jsonb->>'language'='de'`, 1)
	suite.count(t, `issues`, 0)
}

func TestTranslationAlertRecheckSeesNewEligibleSource(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.ageMissingWants(t)
	ctx := t.Context()
	var before observation
	if err := suite.catalog.WithSubtitleLock(ctx, func() error {
		owner, _, err := suite.owner(ctx, video.ID, 0)
		if err != nil {
			return err
		}
		state, err := suite.title(ctx, owner)
		if err != nil {
			return err
		}
		file, ok := state.find(video.ID)
		if !ok {
			t.Fatal("fixture video missing from catalog")
		}
		observed, handle, err := suite.observe(ctx, state, file)
		if err != nil {
			return err
		}
		before = observed
		return handle.Close()
	}); err != nil {
		t.Fatal(err)
	}
	// Insert a sidecar between a no-source decision and its locked recheck.
	suite.sidecar(t, video, "fr", "", text)
	if err := suite.openIssue(ctx, before, Want{Language: "en"}, false); err != nil && !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatal(err)
	}
	suite.count(t, `issues`, 0)
}
