package transcoding

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

const libraryTask = "transcoding.library"

// LibraryJob discovers work from stored snapshots. The shared worker, not this
// job, opens and probes a candidate and publishes its preparation outcome.
type LibraryJob struct {
	catalog  *library.Library
	issues   *tasks.Store
	worker   *Worker
	preparer *Preparer
	handle   *tasks.Handle
}

// Register schedules the daily discovery in server-local time.
func (s *LibraryJob) Register(m *tasks.Manager) {
	s.handle = m.Register(tasks.Job{Name: libraryTask, Schedule: "30 4 * * *", Run: s.discover})
}

func (s *LibraryJob) discover(ctx context.Context, report *tasks.Report) error {
	files, err := s.catalog.TranscodeCandidates(ctx)
	if err != nil {
		return err
	}
	for _, candidate := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		var snap ffprobe.Snapshot
		var plan StreamPlan
		err := json.Unmarshal([]byte(candidate.MediaInfo), &snap)
		if err == nil {
			plan, err = Select(filepath.Ext(candidate.Path), snap, candidate.Original, candidate.Languages)
		}
		if recordErr := s.catalog.RecordTranscodeDecision(ctx, candidate, err == nil && plan.Rewrite); recordErr != nil {
			return recordErr
		}
		if err == nil && plan.Rewrite {
			if err := s.enqueue(candidate); err != nil {
				return err
			}
			continue
		}
		if err := s.catalog.ReconcileTranscodeDecision(ctx, candidate, func() error { return report.Reconcile(ctx, fileScope(candidate.ID), fileIssues(candidate, err)) }); err != nil {
			return err
		}
	}
	previous, err := s.issues.ListIssues(ctx, true)
	if err != nil {
		return err
	}
	for _, issue := range previous {
		if issue.Source != libraryTask {
			continue
		}
		id, err := strconv.ParseInt(issue.Scope, 10, 32)
		if err != nil {
			continue
		}
		if err := s.catalog.WithTranscodeRow(ctx, int32(id), func(exists bool) error {
			if exists {
				return nil
			}
			return s.handle.Clear(ctx, issue.Scope)
		}); err != nil {
			return err
		}
	}
	return nil
}
func fileScope(id int32) string { return strconv.FormatInt(int64(id), 10) }
func fileIssues(f library.TranscodeFile, err error) []tasks.Issue {
	if err == nil {
		return nil
	}
	return []tasks.Issue{{Subject: f.Path, Reason: "transcode_failed", Params: map[string]string{"error": err.Error()}}}
}
