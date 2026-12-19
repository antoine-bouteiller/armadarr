package subtitles

import (
	"context"
	"strconv"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
)

const (
	searchSource tasks.IssueSource = "subtitles.search"
	checkSource  tasks.IssueSource = "subtitles.check"
)

type issueChange struct {
	sidecar, reason string
	generation      *library.FileIdentity
}

type issueKey struct {
	source  tasks.IssueSource
	subject string
}

func (s *Service) scopeIssues(ctx context.Context, scope string) (map[issueKey]tasks.StoredIssue, error) {
	rows, err := s.queries.ScopeIssues(ctx, scope)
	if err != nil {
		return nil, err
	}
	issues := make(map[issueKey]tasks.StoredIssue, len(rows))
	for _, row := range rows {
		source := tasks.IssueSource(row.Source)
		issues[issueKey{source, row.Subject}] = tasks.StoredIssue{
			ID: row.ID, Source: source, FirstSeenAt: row.FirstSeenAt,
			Issue: tasks.Issue{Subject: row.Subject, Reason: tasks.IssueReason(row.Reason), Params: row.Params},
		}
	}
	return issues, nil
}

func decimal(id int32) string { return strconv.FormatInt(int64(id), 10) }

func issueParams(tmdbID, mediaID int32, language string) map[string]string {
	return map[string]string{"tmdb_id": decimal(tmdbID), "media_file_id": decimal(mediaID), "language": language}
}

// Rebuild both whole scopes, including dismissed siblings, under the catalog lock.
func (s *Service) reconcile(ctx context.Context, state titleState, change issueChange) error {
	scope := state.scope()
	previous, err := s.scopeIssues(ctx, scope)
	if err != nil {
		return err
	}
	var missing, unverified []tasks.Issue
	for _, item := range state.videos {
		file := item.file
		params := func(language string) map[string]string { return issueParams(state.title.TMDBID, file.ID, language) }
		if !Ready(file) {
			for _, old := range previous {
				if old.Source == searchSource && old.Reason == "missing_subtitle" && old.Params["media_file_id"] == decimal(file.ID) {
					missing = append(missing, old.Issue)
				}
			}
		}
		for _, want := range item.missing {
			if want.Forced {
				continue
			}
			subject := sidecarPath(file.Path, want)
			old := previous[issueKey{searchSource, subject}]
			values := params(want.Language)
			// Only the job opens a missing issue. Reconcile keeps it while the same file still misses it.
			if old.Params["media_file_id"] != values["media_file_id"] || old.Params["language"] != want.Language {
				continue
			}
			missing = append(missing, tasks.Issue{Subject: subject, Reason: "missing_subtitle", Params: values})
		}
		for _, sub := range file.Subtitles {
			if sub.Verdict != "inconclusive" {
				continue
			}
			values := params(sub.Language)
			prior := previous[issueKey{checkSource, sub.Path}].Params
			values["reason"] = ""
			if prior["media_file_id"] == values["media_file_id"] && prior["language"] == sub.Language {
				values["reason"] = prior["reason"]
			}
			if sub.Path == change.sidecar && sub.Generation != nil && change.generation != nil && *sub.Generation == *change.generation {
				values["reason"] = change.reason
			}
			unverified = append(unverified, tasks.Issue{Subject: sub.Path, Reason: "unverified_subtitle", Params: values})
		}
	}
	if err = s.issues.Reporter(searchSource).Reconcile(ctx, scope, missing); err != nil {
		return err
	}
	return s.issues.Reporter(checkSource).Reconcile(ctx, scope, unverified)
}

// Interrupted title removals can leave either scope behind. Do not touch task-run issues.
func (s *Service) clearOrphans(ctx context.Context) error {
	return s.catalog.WithSubtitleLock(ctx, func() error {
		scopes, err := s.queries.OrphanScopes(ctx)
		if err != nil {
			return err
		}
		for _, scope := range scopes {
			for _, source := range []tasks.IssueSource{searchSource, checkSource} {
				if err := s.issues.Reporter(source).Reconcile(ctx, scope, nil); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
