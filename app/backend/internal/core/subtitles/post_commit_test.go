package subtitles

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

type afterCommit func()

func (afterCommit) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (after afterCommit) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if data.Err == nil && data.CommandTag.String() == "COMMIT" {
		after()
	}
}

func (suite *fixture) cancelOnCommit(t *testing.T, probe string, args ...any) (*Service, context.Context) {
	t.Helper()
	request, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	config := suite.pool.Config()
	config.ConnConfig.Tracer = afterCommit(func() {
		if request.Err() != nil {
			return
		}
		// A separate, untraced connection sees only committed data. Probe before
		// the action can resume and settle the journal or reconcile issues.
		var committed bool
		if err := suite.pool.QueryRow(t.Context(), probe, args...).Scan(&committed); err != nil {
			t.Errorf("observe committed change: %v", err)
		} else if committed {
			cancel()
		}
	})
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return New(pool, library.New(library.NewStore(pool), library.Dependencies{}), nil, nil, nil, nil), request
}

func TestReviewReconcilesAfterCommitCancelsRequest(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "inconclusive", text)
	suite.runJob(t)
	suite.count(t, `issues WHERE source='subtitles.check'`, 1)

	service, ctx := suite.cancelOnCommit(t, `SELECT EXISTS (SELECT FROM subtitle_files WHERE id=$1 AND verdict='passed')
		AND EXISTS (SELECT FROM issues WHERE source='subtitles.check' AND subject=$2)`, sub.ID, sub.Path)
	err := service.Review(ctx, sub.ID, *sub.Generation, true)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("verdict commit did not cancel the request")
	}
	suite.count(t, `subtitle_files WHERE verdict='passed'`, 1)
	if err != nil {
		t.Errorf("committed review returned an error: %v", err)
	}
	suite.count(t, "issues", 0)
}

func TestDeleteReconcilesAfterJournalCommitCancelsRequest(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "inconclusive", text)
	suite.runJob(t)
	suite.count(t, `issues WHERE source='subtitles.check'`, 1)

	service, ctx := suite.cancelOnCommit(t, `SELECT EXISTS (SELECT FROM file_publications WHERE root_folder_id=$1 AND phase='committed')`, suite.root.ID)
	err := service.Delete(ctx, sub.ID, *sub.Generation)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("journal commit did not cancel the request")
	}
	suite.count(t, `history WHERE event='subtitle_deleted'`, 1)
	suite.count(t, "file_publications", 0)
	suite.count(t, "subtitle_files", 0)
	if _, statErr := os.Stat(sub.Path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("committed delete left the sidecar: %v", statErr)
	}
	if err != nil {
		t.Errorf("committed delete returned an error: %v", err)
	}
	if issues := suite.stored(t); len(issues) != 1 || issues[0].Source != searchSource || issues[0].Subject != sidecarPath(file.Path, Want{Language: "en"}) || issues[0].Params["alert"] != "false" {
		t.Fatalf("after committed delete: %+v", issues)
	}
}

func TestCommittedReviewLogsIssueRefreshFailureWithoutFailing(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	sub := suite.sidecar(t, file, "en", "inconclusive", text)
	suite.runJob(t)
	suite.count(t, `issues WHERE source='subtitles.check'`, 1)
	suite.exec(t, `CREATE TABLE pinned_issue (id integer CONSTRAINT pin_issue REFERENCES issues(id)); INSERT INTO pinned_issue SELECT id FROM issues`)

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	if err := suite.Review(t.Context(), sub.ID, *sub.Generation, true); err != nil {
		t.Errorf("committed review returned an issue refresh error: %v", err)
	}
	suite.count(t, `subtitle_files WHERE verdict='passed'`, 1)
	suite.count(t, `issues WHERE source='subtitles.check'`, 1)
	if !strings.Contains(logs.String(), `pin_issue`) {
		t.Fatalf("refresh failure not logged: %s", &logs)
	}
}
