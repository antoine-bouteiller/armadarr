package importing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func TestPassRequestRejectsAReplacedAttribution(t *testing.T) {
	fixture := newPublisher(t, library.MediaMovie, "Film.2000.mp4")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	stopped := make(chan struct{})
	go func() { defer close(stopped); fixture.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-stopped })
	if err := fixture.requestPass(ctx, request{work: fixture.w}); err != nil {
		t.Fatalf("scheduling the current attribution: %v", err)
	}
	stale := fixture.w
	old := *stale.item.Link
	old.LinkedAt = old.LinkedAt.Add(-time.Second)
	stale.item.Link = &old
	if err := fixture.requestPass(ctx, request{work: stale, retryID: 7}); !errors.Is(err, activity.ErrConflict) {
		t.Fatalf("scheduling an obsolete import decision returned %v", err)
	}
}
