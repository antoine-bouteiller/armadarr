package subtitles

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// Observe the waiter's cancellation select without sleeping or cancelling the waiter.
type waitObservedContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (ctx *waitObservedContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.entered) })
	return ctx.Context.Done()
}

func TestWaitingCardSearchRereadsWantsAfterScheduledInstall(t *testing.T) {
	suite := newFixture(t)
	file := suite.movie(t, 600)
	vad, plain, _ := suite.timedVideo(t, file)
	stub := suite.configure(t, "hit")
	stub.bodies["hit"] = plain
	dir := os.DirFS(filepath.Dir(file.Path))

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	waiting := &waitObservedContext{Context: ctx, entered: make(chan struct{})}
	type outcome struct {
		installed int
		err       error
		body      string
		readErr   error
	}
	result := make(chan outcome, 1)
	var pause sync.Once
	suite.detector = searchDetectorFunc(func(_ context.Context, _ []string) ([][][2]time.Duration, error) {
		pause.Do(func() {
			workers.Go(func() {
				rows, err := suite.Search(waiting, file.ID)
				body, readErr := fs.ReadFile(dir, "Film.en.srt")
				result <- outcome{len(rows), err, string(body), readErr}
			})
			select {
			case <-waiting.entered:
			case early := <-result:
				t.Fatalf("card search returned before job could install: %+v", early)
			case <-ctx.Done():
				t.Fatal("card search never reached the wait")
			}
		})
		return vad.intervals, nil
	})
	if err := suite.run(ctx, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case resumed := <-result:
		if resumed.err != nil || resumed.installed != 0 || resumed.readErr != nil || resumed.body != plain {
			t.Fatalf("resumed search: installed %d, search error %v, saw job's bytes %t, read error %v", resumed.installed, resumed.err, resumed.body == plain, resumed.readErr)
		}
	case <-ctx.Done():
		t.Fatal("card search did not resume after the job installed")
	}
	if len(stub.queries) != 1 || stub.queries[0].Interactive || !slices.Equal(stub.downloads, []string{"hit"}) {
		t.Fatalf("expected only the scheduled provider calls; searches %+v, downloads %v", stub.queries, stub.downloads)
	}
	suite.count(t, "history WHERE event='subtitle_downloaded'", 1)
}

type searchDetectorFunc func(context.Context, []string) ([][][2]time.Duration, error)

func (detect searchDetectorFunc) Detect(ctx context.Context, paths []string) ([][][2]time.Duration, error) {
	return detect(ctx, paths)
}

func truncatedTrack(t *testing.T, plain string) string {
	t.Helper()
	cues, err := transcoding.ParseSRT([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	// Match the early speech windows but omit the final ones, without failing shape.
	cues = slices.DeleteFunc(cues, func(cue transcoding.Cue) bool { return cue.Start >= 13*time.Minute })
	return string(transcoding.FormatSRT(cues))
}

func TestConcurrentSearchesBlockSameDriverKeyOnce(t *testing.T) {
	suite := newFixture(t)
	first, second := suite.movie(t, 600), suite.movie(t, 601)
	vad, plain, _ := suite.timedVideo(t, first)
	suite.timedVideo(t, second)
	stub := suite.configure(t, "shared")
	stub.bodies["shared"] = truncatedTrack(t, plain)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	entered, release := make(chan struct{}, 2), make(chan struct{})
	suite.detector = searchDetectorFunc(func(ctx context.Context, _ []string) ([][][2]time.Duration, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return vad.intervals, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	type outcome struct {
		rows []library.SubtitleFile
		err  error
	}
	results := make(chan outcome, 2)
	for _, file := range []library.MediaFile{first, second} {
		workers.Go(func() {
			rows, err := suite.Search(ctx, file.ID)
			results <- outcome{rows, err}
		})
	}
	for range 2 {
		select {
		case <-entered:
		case result := <-results:
			t.Fatalf("search finished before both downloads reached timing: %+v", result)
		case <-ctx.Done():
			t.Fatal("both downloads did not reach timing")
		}
	}
	close(release)
	for range 2 {
		result := <-results
		if result.err != nil || len(result.rows) != 0 {
			t.Fatalf("invalid candidate should not install: %+v", result)
		}
	}
	if !slices.Equal(stub.downloads, []string{"shared", "shared"}) {
		t.Fatalf("expected both videos to check the same key: downloads %v", stub.downloads)
	}
	assertNoSearchSidecar(t, first)
	assertNoSearchSidecar(t, second)
	suite.count(t, "subtitle_files", 0)
	suite.count(t, "subtitle_blocklist WHERE provider='opensubtitlescom' AND provider_subtitle_id='shared' AND title='Release shared'", 1)
	suite.count(t, `history WHERE event='subtitle_blocklisted' AND data::jsonb->>'reason'='truncated'`, 1)
	suite.count(t, "history", 1)
	suite.count(t, "issues WHERE reason='missing_subtitle'", 2)
}
