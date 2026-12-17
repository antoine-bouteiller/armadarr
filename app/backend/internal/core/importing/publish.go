package importing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

type publishProblem struct {
	reason tasks.IssueReason
	err    error
}

func (p publishProblem) Error() string { return p.err.Error() }
func (p publishProblem) Unwrap() error { return p.err }

func (match fileMatch) title() library.Title {
	if match.Movie != nil {
		return match.Movie.Title
	}
	return match.Series.Title
}

func (match fileMatch) target() activity.ImportTarget {
	if match.Movie != nil {
		return activity.ImportTarget{MovieID: match.Movie.ID}
	}
	return activity.ImportTarget{SeriesID: match.Series.ID, EpisodeID: match.Episode.ID}
}

func (match fileMatch) existing() *library.MediaFile {
	if match.Movie != nil {
		return match.Movie.File
	}
	return match.Episode.File
}

func (match fileMatch) retired() *library.MediaFile {
	old := match.existing()
	if old != nil && match.Series != nil {
		for _, season := range match.Series.Seasons {
			for _, other := range season.Episodes {
				if other.ID != match.Episode.ID && other.File != nil && other.File.ID == old.ID {
					return nil
				}
			}
		}
	}
	return old
}

// current reads the target by catalog ID, never by its old filename or the grab prediction.
func (s *Service) current(ctx context.Context, match fileMatch) (fileMatch, error) {
	if match.Movie != nil {
		movie, err := s.catalog.GetMovie(ctx, match.Movie.ID)
		match.Movie = &grabbing.CatalogMovie{Movie: movie}
		return match, err
	}
	series, err := s.catalog.GetSeries(ctx, match.Series.ID)
	if err != nil {
		return match, err
	}
	match.Series = &grabbing.CatalogSeries{Series: series}
	for _, season := range series.Seasons {
		for _, ep := range season.Episodes {
			if ep.ID == match.Episode.ID {
				match.Episode = &grabbing.CoveredEpisode{Episode: ep, SeasonNumber: season.Number, SeriesID: series.ID, Selected: season.Selected}
				return match, nil
			}
		}
	}
	return match, activity.ErrConflict
}

// importCandidate owns scratch only when the shared worker elects this job.
type importCandidate struct {
	service     *Service
	work        itemWork
	file        inspectedVideo
	langs       library.Languages
	before      fileMatch
	staged      stagedImport
	publication *library.Publication
	backups     []library.PublicationBackup
}

func (candidate *importCandidate) credit(ctx context.Context, locked *activity.Locked) error {
	credited, err := locked.ImportCredited(ctx, candidate.work.session, *candidate.work.item.Link, candidate.file.target())
	if credited && err == nil {
		return activity.ErrImportCredited
	}
	return err
}

func (candidate *importCandidate) eligible(ctx context.Context) error {
	return candidate.service.withLive(ctx, candidate.work, func(locked *activity.Locked) error { return candidate.credit(ctx, locked) })
}

// publish imports one matched video. A nonempty reason is a per-file issue;
// an error without a reason asks the coordinator to reconsider the pass.
func (s *Service) publish(ctx context.Context, work itemWork, file inspectedVideo) (tasks.IssueReason, error) {
	candidate := importCandidate{service: s, work: work, file: file}
	if err := candidate.eligible(ctx); err != nil {
		if errors.Is(err, activity.ErrImportCredited) {
			return "", nil
		}
		return "", err
	}
	languages, err := s.catalog.Languages(ctx)
	if err != nil {
		return "", err
	}
	candidate.langs = languages
	// A replacement session/attribution may not use the outcome of a publisher fenced out by its gate.
	key := transcoding.Key{Source: fmt.Sprintf("download/%d/%s/%d/%s/%s", work.clientID, work.session, work.item.Link.LinkedAt.UnixMicro(), work.item.ID, file.Source.Name), Identity: file.Source.Identity, Original: file.title().OriginalLanguage, Languages: languages}
	ticket, err := s.worker.Submit(key, transcoding.Job{Open: candidate.open, Prepare: candidate.prepare, Publish: candidate.install})
	if err != nil {
		return "", err
	}
	if ticket.Coalesced {
		err = ticket.WaitPrepared(ctx)
	} else {
		err = ticket.Wait(ctx)
	}
	switch {
	case err == nil || errors.Is(err, activity.ErrImportCredited):
		return "", nil
	case ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, activity.ErrConflict) || errors.Is(err, library.ErrNotFound):
		return "", err
	}
	var problem publishProblem
	if errors.As(err, &problem) {
		return problem.reason, problem.err
	}
	return failedFile, err
}

func (candidate *importCandidate) open(ctx context.Context) (*os.File, error) {
	if err := candidate.eligible(ctx); err != nil {
		return nil, err
	}
	return candidate.file.Source.Open()
}

func (candidate *importCandidate) prepare(ctx context.Context, src *os.File) (_ transcoding.Prepared, err error) {
	video := candidate.file
	candidate.before, err = candidate.service.current(ctx, video.fileMatch)
	if err != nil {
		return transcoding.Prepared{}, err
	}
	title := candidate.before.title()
	if title.Path != video.title().Path || title.OriginalLanguage != video.title().OriginalLanguage {
		return transcoding.Prepared{}, activity.ErrConflict
	}
	candidate.publication, err = candidate.service.catalog.BeginImport(ctx, video.Parsed.Kind, title.Path)
	if err != nil {
		return transcoding.Prepared{}, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, candidate.publication.Discard(context.WithoutCancel(ctx)))
		}
	}()
	candidate.backups, err = candidate.publication.ImportBackups(title.Path, candidate.before.retired())
	if err != nil {
		return transcoding.Prepared{}, err
	}
	prepared, err := candidate.service.preparer.PrepareFile(ctx, src, title.OriginalLanguage, candidate.langs, candidate.publication.Stage())
	if err != nil {
		return transcoding.Prepared{}, publishProblem{activity.ImportTranscodeFailed, err}
	}
	mode, err := candidate.service.catalog.MediaManagement(ctx)
	if err != nil {
		return transcoding.Prepared{}, err
	}
	candidate.staged, err = stageImport(ctx, candidate.publication.Stage(), src, video, prepared, mode.ImportMode)
	if err != nil {
		return transcoding.Prepared{}, err
	}
	return prepared, nil
}

func (candidate *importCandidate) install(ctx context.Context, _ *os.File, prepared transcoding.Prepared) (err error) {
	publication := candidate.publication
	defer func() { err = errors.Join(err, publication.Discard(context.WithoutCancel(ctx))) }()
	work := candidate.work
	return candidate.service.withLive(ctx, work, func(locked *activity.Locked) error {
		var release library.ImportRelease
		return publication.Finish(ctx, func() (library.PublicationPlan, error) {
			if err := candidate.credit(ctx, locked); err != nil {
				return library.PublicationPlan{}, err
			}
			var err error
			release, err = candidate.recheck(ctx, candidate.staged, prepared)
			if err != nil {
				return library.PublicationPlan{}, err
			}
			return publication.PlanImport(&release, candidate.backups)
		}, func(txn pgx.Tx) error {
			if err := publication.WriteImport(ctx, txn, &release); err != nil {
				return err
			}
			return locked.RecordImport(ctx, txn, work.session, *work.item.Link, candidate.file.Source.Name, candidate.file.target())
		})
	})
}

// recheck runs under both the client gate and catalog lock: never call the remote client here.
func (candidate *importCandidate) recheck(ctx context.Context, staged stagedImport, prepared transcoding.Prepared) (library.ImportRelease, error) {
	var empty library.ImportRelease
	service, video := candidate.service, candidate.file
	live, err := service.current(ctx, video.fileMatch)
	if err != nil {
		return empty, err
	}
	languages, err := service.catalog.Languages(ctx)
	if err != nil {
		return empty, err
	}
	before := candidate.before
	if languages != candidate.langs || live.title().OriginalLanguage != before.title().OriginalLanguage || live.title().Path != before.title().Path || !sameOldFile(before.existing(), live.existing()) || !sameOldFile(before.retired(), live.retired()) {
		return empty, activity.ErrConflict
	}
	if err := video.Source.Validate(); err != nil {
		return empty, err
	}
	if err := candidate.protectSeedingNames(); err != nil {
		return empty, err
	}
	for _, sub := range staged.subs {
		if sub.source != nil {
			if err := sub.source.Validate(); err != nil {
				return empty, err
			}
		}
	}
	// A torrent may name a whole season. Score and remember the same per-file release the inspector parsed.
	filename := filepath.Base(video.Source.Name)
	scene := strings.TrimSuffix(filename, filepath.Ext(filename))
	replace, formats, err := grabbing.AssessImport(ctx, service.pool, live.title(), live.Parsed, scene, video.Source.Identity.SizeBytes, live.existing())
	if err != nil {
		return empty, err
	}
	if !replace {
		return empty, publishProblem{activity.ImportNotAnUpgrade, errors.New("release does not upgrade the current file")}
	}
	templates, err := service.profiles.Naming(ctx)
	if err != nil {
		return empty, err
	}
	name, err := renderName(templates, live, "", filename, prepared.Snapshot, formats)
	if err != nil {
		return empty, err
	}
	if !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return empty, fmt.Errorf("invalid rendered name: %q", name)
	}
	return staged.release(live, name, scene, prepared)
}

// The download root may overlap a registered library root. Another hardlink in
// the library is safe to retire, but never rename the seeding directory entry.
func (candidate *importCandidate) protectSeedingNames() error {
	root := filepath.Dir(candidate.before.title().Path)
	check := func(source sourceFile) error {
		for _, backup := range candidate.backups {
			if source.Identity != backup.Identity {
				continue
			}
			from, err := os.Stat(filepath.Dir(filepath.Join(source.savePath, source.Name)))
			if err != nil {
				return err
			}
			to, err := os.Stat(filepath.Dir(filepath.Join(root, backup.Path)))
			if err != nil {
				return err
			}
			if os.SameFile(from, to) {
				return fmt.Errorf("refusing to retire a seeding file: %q", source.Name)
			}
		}
		return nil
	}
	if err := check(candidate.file.Source); err != nil {
		return err
	}
	for _, sub := range candidate.file.Sidecars {
		if err := check(sub.Source); err != nil {
			return err
		}
	}
	return nil
}

func sameOldFile(a, b *library.MediaFile) bool {
	if a == nil || b == nil {
		return a == b
	}
	sameBits := func(a, b *uint64) bool { return a == b || a != nil && b != nil && *a == *b }
	return a.ID == b.ID && a.Path == b.Path && a.SizeBytes == b.SizeBytes && a.ModifiedAt.Equal(b.ModifiedAt) && slices.EqualFunc(a.Subtitles, b.Subtitles, func(a, b library.SubtitleFile) bool {
		return a.ID == b.ID && a.Path == b.Path && a.SizeBytes == b.SizeBytes && a.ModifiedAt.Equal(b.ModifiedAt) && sameBits(a.Device, b.Device) && sameBits(a.Inode, b.Inode)
	})
}

type stagedSubtitle struct {
	stage, extension string
	source           *sourceFile
	library.SubtitleFile
}
type stagedImport struct {
	video string
	subs  []stagedSubtitle
}

func (sub stagedSubtitle) suffix() string {
	name := "." + sub.Language
	if sub.Forced {
		name += ".forced"
	}
	if sub.HearingImpaired {
		name += ".sdh"
	}
	return name + sub.extension
}

func stageImport(ctx context.Context, stage *os.Root, src *os.File, file inspectedVideo, prepared transcoding.Prepared, mode string) (stagedImport, error) {
	staged := stagedImport{video: prepared.StagedMP4}
	if staged.video == "" {
		staged.video = "video.mp4"
		if err := stageHardlinkOrCopy(ctx, file.Source, mode, stage, staged.video); err != nil {
			return staged, err
		}
	}
	for _, sub := range prepared.Sidecars {
		staged.subs = append(staged.subs, stagedSubtitle{stage: sub.Path, extension: ".srt", SubtitleFile: library.SubtitleFile{Language: sub.Language, Forced: sub.Forced, HearingImpaired: sub.HearingImpaired, Origin: "extracted"}})
	}
	torrent, err := checkTorrentSidecars(ctx, stage, src, prepared.StagedMP4, file.Sidecars)
	if err != nil {
		return staged, err
	}
	preferred := make(map[string]bool)
	for _, sub := range staged.subs {
		preferred[sub.suffix()] = true
	}
	plain := make(map[string]bool)
	for _, sub := range torrent {
		if !sub.HearingImpaired && !sub.normalizedSDH {
			plain[sub.suffix()] = true
		}
	}
	for i, sub := range torrent {
		suffix := sub.suffix()
		if preferred[suffix] || sub.normalizedSDH && plain[suffix] {
			continue
		}
		sub.stage = fmt.Sprintf("external-%d", i)
		if err := sub.writeStage(ctx, stage, mode); err != nil {
			return staged, err
		}
		staged.subs = append(staged.subs, sub.stagedSubtitle)
	}
	return staged, nil
}

func (staged stagedImport) release(live fileMatch, name, scene string, prepared transcoding.Prepared) (library.ImportRelease, error) {
	target := live.target()
	quality, group := live.Parsed.Quality(), live.Parsed.ReleaseGroup()
	revision := max(1, quality.Version)
	if revision > math.MaxInt32 {
		return library.ImportRelease{}, fmt.Errorf("invalid release revision: %d", revision)
	}
	release := library.ImportRelease{TitlePath: live.title().Path, MovieID: target.MovieID, SeriesID: target.SeriesID, EpisodeID: target.EpisodeID, Stages: []string{staged.video}, File: library.MediaFile{Path: filepath.Join(live.title().Path, name), Quality: cmp.Or(quality.Name, "Unknown"), QualityRevision: int32(revision), Snapshot: &prepared.Snapshot}}
	if old := live.retired(); old != nil {
		release.RetireID = old.ID
	}
	if scene != "" {
		release.File.SceneName = &scene
	}
	if group != "" {
		release.File.ReleaseGroup = &group
	}
	if live.Parsed.Movie != nil && live.Parsed.Movie.Edition != "" {
		release.File.Edition = &live.Parsed.Movie.Edition
	}
	stem := strings.TrimSuffix(release.File.Path, filepath.Ext(name))
	for _, sub := range staged.subs {
		sidecar := sub.SubtitleFile
		sidecar.Path = stem + sub.suffix()
		release.File.Subtitles = append(release.File.Subtitles, sidecar)
		release.Stages = append(release.Stages, sub.stage)
	}
	return release, nil
}
