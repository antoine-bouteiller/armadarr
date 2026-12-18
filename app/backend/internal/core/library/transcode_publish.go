package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/ffprobe"
)

// FinishTranscode retains the existing file ID and stem. The validated MP4
// and SRT names are direct children of this operation's private stage.
func (p *Publication) FinishTranscode(ctx context.Context, candidate TranscodeFile, mp4 string, snapshot ffprobe.Snapshot, sidecars []string) error {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	type stagedFile struct {
		path, target string
		identity     FileIdentity
		sub          subtitleName
	}
	var files []stagedFile
	return p.Finish(ctx, func() (PublicationPlan, error) {
		var plan PublicationPlan
		if err := p.library.checkTranscodeIdentity(ctx, candidate); err != nil {
			return plan, err
		}
		if p.registered.ID != candidate.RootID || !directName(mp4) || mp4 != strings.TrimSuffix(filepath.Base(candidate.Path), filepath.Ext(candidate.Path))+".mp4" {
			return plan, fmt.Errorf("%w: unexpected MP4 name %q", ErrInvalidArgument, mp4)
		}
		rel, err := filepath.Rel(candidate.rootPath, candidate.Path)
		if err != nil {
			return plan, err
		}
		plan.Backups = append(plan.Backups, PublicationBackup{Path: rel, Identity: candidate.Identity})
		parent, _, err := candidate.parent()
		if err != nil {
			return plan, err
		}
		defer parent.Close()
		for i, name := range append([]string{mp4}, sidecars...) {
			if !directName(name) {
				return plan, fmt.Errorf("invalid stage name %q", name)
			}
			identity, err := inspectChild(p.stage, name, nil)
			if err != nil {
				return plan, err
			}
			output := stagedFile{path: filepath.Join(filepath.Dir(candidate.Path), name), target: filepath.Join(filepath.Dir(rel), name), identity: identity}
			if i > 0 {
				var ok bool
				output.sub, ok = parseSidecar(mp4, name)
				if !ok || filepath.Ext(name) != ".srt" {
					return plan, fmt.Errorf("invalid extracted sidecar %q", name)
				}
				backup, err := p.library.transcodeSidecarBackup(ctx, candidate, parent, output.path, output.target)
				if err != nil {
					return plan, err
				}
				if backup != nil {
					plan.Backups = append(plan.Backups, *backup)
				}
			}
			files = append(files, output)
			plan.Installs = append(plan.Installs, PublicationInstall{Stage: name, Path: output.target})
		}
		return plan, nil
	}, func(transaction pgx.Tx) error {
		root, err := openScanRoot(p.registered.Path)
		if err != nil {
			return err
		}
		defer root.Close()
		stat := func(file stagedFile) (FileIdentity, error) {
			identity, err := inspectPublicationFile(root, file.target, nil)
			if err == nil && identity != file.identity {
				err = fmt.Errorf("installed file changed: %q", file.path)
			}
			return identity, err
		}
		video := files[0]
		identity, err := stat(video)
		if err != nil {
			return err
		}
		queries := p.library.store.queries.WithTx(transaction)
		if err := candidate.updateTranscode(ctx, queries, video.path, identity.SizeBytes, time.Unix(0, identity.MTimeNS), string(raw)); err != nil {
			return err
		}
		for _, subtitle := range files[1:] {
			identity, err := stat(subtitle)
			if err != nil {
				return err
			}
			modified := subtitleCatalogModifiedAt(identity)
			count, err := queries.UpsertTranscodeSubtitle(ctx, sqlc.UpsertTranscodeSubtitleParams{
				MediaFileID: candidate.ID, Path: subtitle.path, Language: sqlc.Language(subtitle.sub.language),
				Forced: subtitle.sub.forced, HearingImpaired: subtitle.sub.hearingImpaired, SizeBytes: identity.SizeBytes,
				ModifiedAt: dbTimestamp(&modified), Device: subtitleCatalogBits(identity.Device), Inode: subtitleCatalogBits(identity.Inode),
			})
			if err != nil {
				return err
			}
			if count != 1 {
				return fmt.Errorf("%w: sidecar %q has another owner", ErrFailedPrecondition, subtitle.path)
			}
		}
		return nil
	})
}

// Back up only a catalogued sidecar of this video. An untracked file at the
// target is never moved; the journal's exclusive install will reject it.
func (l *Library) transcodeSidecarBackup(ctx context.Context, candidate TranscodeFile, parent *os.Root, path, rel string) (*PublicationBackup, error) {
	row, err := l.store.queries.ReadTranscodeSubtitle(ctx, path)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if row.MediaFileID != candidate.ID {
		return nil, fmt.Errorf("%w: sidecar %q belongs to another video", ErrFailedPrecondition, path)
	}
	info, err := parent.Lstat(filepath.Base(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	identity := IdentifyFile(info)
	subtitle := SubtitleFile{
		SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt.Time,
		Device: subtitleIdentityBits(row.Device), Inode: subtitleIdentityBits(row.Inode),
	}
	if !info.Mode().IsRegular() || !subtitle.MatchesIdentity(identity) {
		return nil, fmt.Errorf("%w: sidecar %q has changed or has no catalog identity", ErrFailedPrecondition, path)
	}
	return &PublicationBackup{Path: rel, Identity: identity}, nil
}

func (l *Library) checkTranscodeIdentity(ctx context.Context, candidate TranscodeFile) error {
	if err := l.checkTranscodeRow(ctx, candidate); err != nil {
		return err
	}
	info, err := candidate.stat()
	if err != nil {
		return err
	}
	if IdentifyFile(info) != candidate.Identity {
		return fmt.Errorf("%w: source %q changed", ErrFailedPrecondition, candidate.Path)
	}
	return nil
}

func (f TranscodeFile) updateTranscode(ctx context.Context, queries *sqlc.Queries, path string, size int64, modified time.Time, raw string) error {
	modified = modified.Truncate(time.Microsecond)
	_, err := queries.UpdateTranscodedFile(ctx, sqlc.UpdateTranscodedFileParams{
		FileID: f.ID, Path: path, SizeBytes: size, ModifiedAt: dbTimestamp(&modified), MediaInfo: raw,
		OldPath: f.Path, OldSizeBytes: f.size, OldModifiedAt: dbTimestamp(&f.modified),
	})
	return err
}

// SaveUnchangedTranscode corrects a stale discovery snapshot when the fresh
// probe requires no rewrite; there are no filesystem changes to install.
func (l *Library) SaveUnchangedTranscode(ctx context.Context, candidate TranscodeFile, snapshot ffprobe.Snapshot) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.checkTranscodeIdentity(ctx, candidate); err != nil {
		return err
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, l.store.pool, func(tx pgx.Tx) error {
		return candidate.updateTranscode(ctx, l.store.queries.WithTx(tx), candidate.Path, candidate.size, candidate.modified, string(raw))
	})
}
