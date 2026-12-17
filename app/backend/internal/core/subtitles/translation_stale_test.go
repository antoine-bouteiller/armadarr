package subtitles

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func TestTranslationCannotPublishAfterItsSourceOrIssueChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *fixture, library.MediaFile, library.SubtitleFile, tasks.StoredIssue)
	}{
		{"same bytes on a different inode", func(t *testing.T, _ *fixture, _ library.MediaFile, source library.SubtitleFile, _ tasks.StoredIssue) {
			replace(t, source.Path, text, source.Generation.MTimeNS)
		}},
		{"unchanged source marked invalid", func(t *testing.T, suite *fixture, _ library.MediaFile, source library.SubtitleFile, _ tasks.StoredIssue) {
			suite.exec(t, `UPDATE subtitle_files SET verdict='invalid' WHERE id=$1`, source.ID)
		}},
		{"issue resolved and reopened at the same age", func(t *testing.T, suite *fixture, video library.MediaFile, _ library.SubtitleFile, issue tasks.StoredIssue) {
			reporter := suite.issues.Reporter(searchSource)
			if err := reporter.Reconcile(t.Context(), issue.Scope, nil); err != nil {
				t.Fatal(err)
			}
			if err := reporter.Reconcile(t.Context(), issue.Scope, []tasks.Issue{issue.Issue}); err != nil {
				t.Fatal(err)
			}
			suite.exec(t, `UPDATE issues SET first_seen_at=$1 WHERE subject=$2`, issue.FirstSeenAt, video.Path)
		}},
		{"first seen changes without changing issue ID", func(t *testing.T, suite *fixture, _ library.MediaFile, _ library.SubtitleFile, issue tasks.StoredIssue) {
			suite.exec(t, `UPDATE issues SET first_seen_at=$1 WHERE id=$2`, issue.FirstSeenAt.Add(-time.Hour), issue.ID)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			suite := newFixture(t)
			video := suite.movie(t, 600)
			source := suite.sidecar(t, video, "fr", "passed", text)
			suite.ageMissingWants(t)
			before := suite.missingIssue(t, video)
			var changed tasks.StoredIssue
			requests := 0
			suite.google(t, func(req *http.Request) int {
				requests++
				if requests != 1 {
					t.Fatal("unexpected request after changing translation inputs")
				}
				expectGoogleWeb(t, req, "fr", "en", "Hello")
				tc.change(t, suite, video, source, before)
				changed = suite.missingIssue(t, video)
				return http.StatusOK
			})
			suite.runJob(t)
			if requests != 1 {
				t.Fatalf("requests = %d; want 1", requests)
			}
			suite.noTranslation(t, video, "en")
			after := suite.missingIssue(t, video)
			if after.ID != changed.ID || !after.FirstSeenAt.Equal(changed.FirstSeenAt) || after.Params["alert"] != "false" {
				t.Fatalf("stale translation changed the current issue: changed %+v; after %+v", changed, after)
			}
		})
	}
}

func TestTranslationCannotPublishAfterTargetChanges(t *testing.T) {
	suite := newFixture(t)
	video := suite.movie(t, 600)
	suite.sidecar(t, video, "fr", "", text)
	suite.ageMissingWants(t)
	before := suite.missingIssue(t, video)
	calls := 0
	suite.google(t, func(req *http.Request) int {
		calls++
		if calls == 1 {
			expectGoogleWeb(t, req, "fr", "en", "Hello")
			if err := suite.catalog.UpdateLanguages(t.Context(), library.Languages{Native: "en", Foreign: "de"}); err != nil {
				t.Fatal(err)
			}
		} else {
			expectGoogleWeb(t, req, "fr", "de", "Hello")
			current := suite.missingIssue(t, video)
			if current.Params["language"] != "de" || current.Params["alert"] != "false" || current.ID != before.ID {
				t.Fatalf("changed target issue at retry: %+v", current)
			}
		}
		return http.StatusOK
	})
	suite.runJob(t)
	if calls != 1 {
		t.Fatalf("first run requests = %d; want 1", calls)
	}
	suite.noTranslation(t, video, "en")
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
	issue := suite.missingIssue(t, video)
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
	if err := suite.enableAlert(ctx, before, Want{Language: "en"}, issue, false); err != nil && !errors.Is(err, library.ErrFailedPrecondition) {
		t.Fatal(err)
	}
	if got := suite.missingIssue(t, video); got.ID != issue.ID || got.Params["alert"] != "false" || !got.FirstSeenAt.Equal(issue.FirstSeenAt) {
		t.Fatalf("stale no-source decision changed the issue: %+v", got)
	}
}
