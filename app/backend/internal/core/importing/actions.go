package importing

import (
	"context"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
)

func (s *Service) completed(clientID int32, itemID string) (itemWork, error) {
	for _, v := range s.queue.Snapshot() {
		if v.ClientID == clientID && v.State.Status == downloadclients.Connected {
			for _, item := range v.Items {
				if item.ID == itemID && eligible(item) {
					return itemWork{clientID, v.State.SessionID, item}, nil
				}
			}
		}
	}
	return itemWork{}, activity.ErrConflict
}

// AssignImportFile matches a listed video to the linked movie or one episode of its series.
func (s *Service) AssignImportFile(ctx context.Context, clientID int32, itemID, file string, issueID int32, movie bool, episodeID int32) error {
	work, err := s.completed(clientID, itemID)
	if err != nil {
		return err
	}
	link := work.item.Link
	target := activity.ImportTarget{MovieID: link.MovieID, SeriesID: link.SeriesID, EpisodeID: episodeID}
	if movie != (link.MovieID != 0) || movie != (episodeID == 0) || !validSourceName(file) || !isImportVideo(file) {
		return activity.ErrConflict
	}
	manifest, err := s.queue.Files(ctx, clientID, work.session, itemID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(manifest.Files, func(f downloadclients.ManifestFile) bool { return f.Name == file && f.Priority > 0 && f.Progress == 1 }) {
		return activity.ErrConflict
	}
	if err = s.withLive(ctx, work, func(l *activity.Locked) error {
		return l.AssignImportFile(ctx, work.session, *link, issueID, file, target)
	}); err != nil {
		return err
	}
	return s.requestPass(ctx, request{work: work})
}

// RetryImport releases the hold on one current failure for the next pass only.
func (s *Service) RetryImport(ctx context.Context, clientID int32, itemID string, issueID int32) error {
	work, err := s.completed(clientID, itemID)
	if err != nil {
		return err
	}
	if err = s.withLive(ctx, work, func(l *activity.Locked) error {
		_, err := l.RetryImportFile(ctx, work.session, *work.item.Link, issueID)
		return err
	}); err != nil {
		return err
	}
	return s.requestPass(ctx, request{work: work, retryID: issueID})
}

func (s *Service) requestPass(ctx context.Context, req request) error {
	req.accepted = make(chan bool, 1)
	select {
	case s.requests <- req:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case ok := <-req.accepted:
		if !ok {
			return activity.ErrConflict
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
