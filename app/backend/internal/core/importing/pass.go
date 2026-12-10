package importing

import (
	"context"
	"fmt"
	"maps"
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
		case activity.ImportFailed, activity.ImportTranscodeFailed, activity.ImportNotAnUpgrade, activity.ImportMultiEpisode:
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
		current[issue.Name] = tasks.Issue{Subject: issue.Name, Reason: tasks.IssueReason(issue.Reason), Message: issueMessage(issue.Reason)}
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
			issue := tasks.Issue{Subject: name, Reason: reason, Message: issueMessage(string(reason))}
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
	return s.reconcile(ctx, work, current)
}

func (s *Service) reconcile(ctx context.Context, w itemWork, issues map[string]tasks.Issue) error {
	return s.withLive(ctx, w, func(l *activity.Locked) error {
		return l.ReconcileImportIssues(ctx, w.session, *w.item.Link, slices.Collect(maps.Values(issues)))
	})
}

func issueMessage(reason string) string {
	switch tasks.IssueReason(reason) {
	case activity.ImportAmbiguous:
		return "The file name matches more than one library title."
	case activity.ImportUnmatchedFile:
		return "The file could not be matched to the linked title."
	case activity.ImportMultiEpisode:
		return "The file names more than one episode."
	case activity.ImportNotAnUpgrade:
		return "The release does not improve the current library file."
	case activity.ImportTranscodeFailed:
		return "Could not prepare and validate the video for import."
	case activity.ImportFailed:
		return "Could not stage or install the file in the library."
	}
	return fmt.Sprintf("Import failed: %s", reason)
}
