package importing

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

func (s *Service) process(ctx context.Context, work itemWork, retryIDs map[int32]bool) error {
	manifest, err := s.queue.Files(ctx, work.clientID, work.session, work.item.ID)
	if err != nil {
		return err
	}
	var previous []activity.ImportIssue
	var assignments map[string]activity.ImportTarget
	link := *work.item.Link
	err = s.withLive(ctx, work, func(l *activity.Locked) error {
		var e error
		if previous, e = l.ImportIssues(ctx, work.session, link); e != nil {
			return e
		}
		assignments, e = l.ImportAssignments(ctx, work.session, link)
		return e
	})
	if err != nil {
		return err
	}
	catalog, err := grabbing.LoadCatalog(ctx, s.pool, time.Now())
	if err != nil {
		return err
	}
	targets := make(map[string]int32, len(assignments))
	for file, target := range assignments {
		targets[file] = target.EpisodeID
	}
	pass, err := inspectManifest(s.downloadRoot, manifest, catalog, link.MovieID, link.SeriesID, targets)
	if err != nil {
		return err
	}
	if link.SeriesID != 0 {
		if err := s.withLive(ctx, work, func(l *activity.Locked) error {
			return l.RecordInspection(ctx, work.session, link, pass.EpisodeIDs, pass.Conclusive)
		}); err != nil {
			return err
		}
	}
	held := map[string]activity.ImportIssue{}
	current := map[string]tasks.Issue{}
	unfinished := map[string]tasks.Issue{}
	for _, issue := range previous {
		unfinished[issue.Subject] = issue.Issue
		switch issue.Reason {
		case activity.ImportFailed, activity.ImportFileFailed, activity.ImportTranscodeFailed, activity.ImportNotAnUpgrade, activity.ImportMultiEpisode:
			held[issue.Subject] = issue
			current[issue.Subject] = issue.Issue
		}
	}
	for _, issue := range pass.Issues {
		old := held[issue.Name]
		if old.ID != 0 && !retryIDs[old.ID] {
			continue
		}
		delete(retryIDs, old.ID)
		current[issue.Name] = importIssue(issue.Name, tasks.IssueReason(issue.Reason), issue.Err)
	}
	for _, video := range pass.Files {
		name := video.Source.Name
		old := held[name]
		if old.ID != 0 && !retryIDs[old.ID] {
			continue
		}
		reason, err := s.publish(ctx, work, video)
		if reason == "" && err != nil {
			return err
		}
		if reason != "" {
			issue := importIssue(name, reason, err)
			current[name], unfinished[name] = issue, issue
		} else {
			delete(current, name)
			delete(unfinished, name)
		}
		// Persist failures and settled retries before a later video can interrupt the pass.
		if reason != "" || retryIDs[old.ID] {
			if err := s.reconcile(ctx, work, unfinished); err != nil {
				return err
			}
		}
		delete(retryIDs, old.ID)
	}
	return s.withLive(ctx, work, func(locked *activity.Locked) error {
		err := locked.ReconcileImportIssues(ctx, work.session, link, slices.Collect(maps.Values(current)))
		if err != nil || len(current) != 0 || len(pass.Files) == 0 {
			return err
		}
		coverage, settled, err := locked.SettledImportCoverage(ctx, work.session, link)
		if err != nil || !settled {
			return err
		}
		remove, err := s.queue.PrepareImportedRemoval(ctx, work.clientID, work.session, work.item, manifest, locked)
		if err != nil || remove == nil {
			return err
		}
		sources := make([]string, 0, len(manifest.Files))
		for _, file := range manifest.Files {
			if !validSourceName(file.Name) {
				return fmt.Errorf("invalid download file path %q", file.Name)
			}
			sources = append(sources, filepath.Join(manifest.SavePath, file.Name))
		}
		problems, err := s.catalog.ImportCopyProblems(ctx, coverage.MovieID, coverage.SeriesID, coverage.EpisodeIDs, sources)
		if err != nil {
			return err
		}
		if len(problems) == 0 {
			return remove()
		}
		var issues []tasks.Issue
		for _, video := range pass.Files {
			if problem := problems[video.target().EpisodeID]; problem != nil {
				issues = append(issues, tasks.Issue{Subject: video.Source.Name, Reason: activity.ImportFileFailed, Params: map[string]string{"error": problem.Error()}})
			}
		}
		if len(issues) == 0 {
			return activity.ErrConflict
		}
		return locked.ReconcileImportIssues(ctx, work.session, link, issues)
	})
}

func (s *Service) reconcile(ctx context.Context, w itemWork, issues map[string]tasks.Issue) error {
	return s.withLive(ctx, w, func(l *activity.Locked) error {
		return l.ReconcileImportIssues(ctx, w.session, *w.item.Link, slices.Collect(maps.Values(issues)))
	})
}

func importIssue(name string, reason tasks.IssueReason, err error) tasks.Issue {
	issue := tasks.Issue{Subject: name, Reason: reason}
	switch reason {
	case activity.ImportTranscodeFailed:
		issue.Params = map[string]string{"error": err.Error()}
	case activity.ImportFailed:
		var pathError *os.PathError
		var linkError *os.LinkError
		switch {
		case errors.As(err, &pathError):
			issue.Reason = activity.ImportFileFailed
			issue.Params = map[string]string{"error": pathError.Error()}
		case errors.As(err, &linkError):
			issue.Reason = activity.ImportFileFailed
			issue.Params = map[string]string{"error": linkError.Error()}
		}
	}
	return issue
}
