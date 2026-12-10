package transcoding

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func sourceKey(t *testing.T, path string) Key {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return Key{Source: path, Identity: library.IdentifyFile(info), Original: "ja", Languages: library.Languages{Native: "de", Foreign: "it"}}
}

func mediaJob(key Key, stage *os.Root, service *Preparer, publish func(context.Context, *os.File, Prepared) error) Job {
	return Job{Open: func(context.Context) (*os.File, error) { return os.Open(key.Source) }, Prepare: func(ctx context.Context, src *os.File) (Prepared, error) {
		return service.PrepareFile(ctx, src, key.Original, key.Languages, stage)
	}, Publish: publish}
} //nolint:gosec // The fixture owns this directory.

func submit(t *testing.T, worker *Worker, key Key, j Job) Ticket {
	t.Helper()
	ticket, err := worker.Submit(key, j)
	if err != nil {
		t.Fatal(err)
	}
	return ticket
}

func waitFor(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for worker")
	}
}

func TestDuplicateWaitsForOutcomeButOnlyElectedJobInstalls(t *testing.T) {
	path := mainFixture(t)
	key := sourceKey(t, path)
	stage := stageRoot(t)
	worker := NewWorker(t.Context())
	t.Cleanup(worker.Close)
	srcOpened, releasePrep, publishing, releaseInstall := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	reporting, releaseReport := make(chan struct{}), make(chan struct{})
	var prepares, installs, reports atomic.Int32
	installed := filepath.Join(t.TempDir(), "installed.mp4")
	job := mediaJob(key, stage, preparer(t, executable(t, "ffmpeg")), func(ctx context.Context, _ *os.File, result Prepared) error {
		installs.Add(1)
		close(publishing)
		select {
		case <-releaseInstall:
		case <-ctx.Done():
			return ctx.Err()
		}
		return os.Rename(filepath.Join(stage.Name(), result.StagedMP4), installed)
	})
	prepare := job.Prepare
	job.Prepare = func(ctx context.Context, src *os.File) (Prepared, error) {
		prepares.Add(1)
		close(srcOpened)
		select {
		case <-releasePrep:
		case <-ctx.Done():
			return Prepared{}, ctx.Err()
		}
		return prepare(ctx, src)
	}
	job.OnOutcome = func(ctx context.Context, _ error) error {
		reports.Add(1)
		close(reporting)
		select {
		case <-releaseReport:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	coalescedJob := Job{OnOutcome: func(context.Context, error) error {
		reports.Add(1)
		return nil
	}}
	elected := submit(t, worker, key, job)
	waitFor(t, srcOpened)
	duplicate := submit(t, worker, key, coalescedJob)
	if elected.Coalesced || !duplicate.Coalesced {
		t.Fatal("duplicate not coalesced")
	}
	close(releasePrep)
	waitFor(t, publishing)
	if err := duplicate.WaitPrepared(t.Context()); err != nil {
		t.Fatal(err)
	}
	late := submit(t, worker, key, coalescedJob)
	if !late.Coalesced {
		t.Fatal("admitted a second publisher before first finished")
	}
	close(releaseInstall)
	waitFor(t, reporting)
	duringReport := submit(t, worker, key, coalescedJob)
	if !duringReport.Coalesced {
		t.Fatal("admitted a second publisher before outcome reporting finished")
	}
	select {
	case <-elected.result.finished:
		t.Fatal("ticket finished before outcome reporting")
	default:
	}
	close(releaseReport)
	for _, ticket := range []Ticket{elected, duplicate, late, duringReport} {
		if err := ticket.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if prepares.Load() != 1 || installs.Load() != 1 || reports.Load() != 1 {
		t.Fatalf("preparations %d, installs %d, reports %d", prepares.Load(), installs.Load(), reports.Load())
	}
	if _, err := os.Stat(installed); err != nil {
		t.Fatal(err)
	}
}

func TestFailedInstallCanBePreparedAndInstalledAgain(t *testing.T) {
	key := sourceKey(t, mainFixture(t))
	worker := NewWorker(t.Context())
	t.Cleanup(worker.Close)
	service := preparer(t, executable(t, "ffmpeg"))
	firstStage := stageRoot(t)
	installErr := errors.New("install failed")
	reportErr := errors.New("report failed")
	var failedStageName string
	job := mediaJob(key, firstStage, service, func(_ context.Context, _ *os.File, r Prepared) error {
		failedStageName = r.StagedMP4
		return installErr
	})
	var reportedOutcome error
	job.OnOutcome = func(_ context.Context, err error) error {
		reportedOutcome = err
		return reportErr
	}
	first := submit(t, worker, key, job)
	if err := first.WaitPrepared(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(t.Context()); !errors.Is(err, installErr) || !errors.Is(err, reportErr) {
		t.Fatalf("terminal error = %v", err)
	}
	if !errors.Is(reportedOutcome, installErr) {
		t.Fatalf("reported outcome = %v", reportedOutcome)
	}
	retryStage := stageRoot(t)
	target := filepath.Join(t.TempDir(), "installed.mp4")
	retry := submit(t, worker, key, mediaJob(key, retryStage, service, func(_ context.Context, _ *os.File, r Prepared) error {
		return os.Rename(filepath.Join(retryStage.Name(), r.StagedMP4), target)
	}))
	if retry.Coalesced {
		t.Fatal("retry coalesced with failed install")
	}
	if err := retry.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	worker.Close()
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
	if _, err := firstStage.Stat(failedStageName); err != nil {
		t.Fatalf("worker removed publisher-owned stage: %v", err)
	}
}

func TestInterruptedEncoderReapedAndRediscovered(t *testing.T) {
	src, _ := validationFixture(t)
	key := sourceKey(t, src)
	before := sha256.Sum256([]byte(read(t, src)))
	pidfile := filepath.Join(t.TempDir(), "processes")
	exe := script(t, fmt.Sprintf("echo $$ >> '%s'\nexec '%s' -re \"$@\"", pidfile, executable(t, "ffmpeg")))
	stage := stageRoot(t)
	worker := NewWorker(t.Context())
	t.Cleanup(worker.Close)
	var installs, reports atomic.Int32
	publish := func(context.Context, *os.File, Prepared) error { installs.Add(1); return nil }
	report := func(context.Context, error) error { reports.Add(1); return nil }
	job := mediaJob(key, stage, preparer(t, exe), publish)
	job.OnOutcome = report
	first := submit(t, worker, key, job)
	partial := filepath.Join(stage.Name(), "Feature.mp4")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if info, err := os.Stat(partial); err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("encoder did not write a partial MP4")
		}
		time.Sleep(10 * time.Millisecond)
	}
	duplicate := submit(t, worker, key, Job{})
	if !duplicate.Coalesced {
		t.Fatal("second preparation admitted")
	}
	queued := submit(t, worker, Key{Source: "waiting"}, Job{
		Open: func(context.Context) (*os.File, error) {
			return nil, errors.New("queued source opened during shutdown")
		},
		OnOutcome: report,
	})
	worker.Close()
	for _, ticket := range []Ticket{first, duplicate, queued} {
		if err := ticket.Wait(t.Context()); !errors.Is(err, context.Canceled) {
			t.Fatalf("interruption = %v", err)
		}
	}
	if reports.Load() != 0 {
		t.Fatalf("shutdown reported %d outcomes", reports.Load())
	}
	checkEmptyStage(t, stage)
	pids := strings.Fields(read(t, pidfile))
	if len(pids) != 1 {
		t.Fatalf("encoder PIDs: %v", pids)
	}
	pid, err := strconv.Atoi(pids[0])
	if err != nil || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Fatalf("encoder %v not reaped", pids)
	}
	if installs.Load() != 0 || sha256.Sum256([]byte(read(t, src))) != before {
		t.Fatal("partial published or source changed")
	}
	restart := NewWorker(t.Context())
	t.Cleanup(restart.Close)
	retry := submit(t, restart, key, mediaJob(key, stage, preparer(t, executable(t, "ffmpeg")), publish))
	if err := retry.Wait(t.Context()); err != nil || installs.Load() != 1 {
		t.Fatalf("restart: %v, %d installs", err, installs.Load())
	}
}

func TestWorkerOpensOnDequeueInArrivalOrderAndRejectsReplacedInode(t *testing.T) {
	src := filepath.Join(t.TempDir(), "movie")
	write(t, src, "file")
	first := sourceKey(t, src)
	changedPath := filepath.Join(t.TempDir(), "changed")
	write(t, changedPath, "file")
	changed := sourceKey(t, changedPath)
	worker := NewWorker(t.Context())
	t.Cleanup(worker.Close)
	started, release := make(chan struct{}), make(chan struct{})
	var order []string
	job := func(key Key) Job {
		return Job{Open: func(context.Context) (*os.File, error) {
			order = append(order, key.Original)
			return os.Open(key.Source)
		}, Prepare: func(context.Context, *os.File) (Prepared, error) { return Prepared{}, nil }, Publish: func(context.Context, *os.File, Prepared) error { return nil }}
	} //nolint:gosec // Test source beneath t.TempDir.
	blocking := job(first)
	blocking.Prepare = func(ctx context.Context, _ *os.File) (Prepared, error) {
		close(started)
		select {
		case <-ctx.Done():
			return Prepared{}, ctx.Err()
		case <-release:
			return Prepared{}, nil
		}
	}
	submit(t, worker, first, blocking)
	waitFor(t, started)
	var tickets []Ticket
	for _, original := range []string{"de", "it", "en"} {
		k := first
		k.Original = original
		tickets = append(tickets, submit(t, worker, k, job(k)))
	}
	changed.Original = "fr"
	stale := submit(t, worker, changed, job(changed))
	info, err := os.Stat(changedPath)
	if err != nil {
		t.Fatal(err)
	}
	replacement := changedPath + ".new"
	write(t, replacement, "swap")
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, changedPath); err != nil {
		t.Fatal(err)
	}
	if len(order) != 1 {
		t.Fatalf("opened while waiting: %v", order)
	}
	close(release)
	for _, ticket := range tickets {
		if err := ticket.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := stale.Wait(t.Context()); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("replaced source: %v", err)
	}
	if got := strings.Join(order, " "); got != "ja de it en fr" {
		t.Fatalf("open order: %s", got)
	}
}
