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
		if err := candidate.updateTranscode(ctx, transaction, video.path, identity.SizeBytes, time.Unix(0, identity.MTimeNS), string(raw)); err != nil {
			return err
		}
		for _, subtitle := range files[1:] {
			identity, err := stat(subtitle)
			if err != nil {
				return err
			}
			tag, err := transaction.Exec(ctx, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,size_bytes,modified_at,added_at,device,inode)
VALUES($1,$2,$3,$4,$5,'extracted',$6,$7,now(),$8,$9)
ON CONFLICT(path) DO UPDATE SET language=EXCLUDED.language,forced=EXCLUDED.forced,hearing_impaired=EXCLUDED.hearing_impaired,
origin='extracted',size_bytes=EXCLUDED.size_bytes,modified_at=EXCLUDED.modified_at,device=EXCLUDED.device,inode=EXCLUDED.inode,
provider=NULL,provider_subtitle_id=NULL,verdict=NULL WHERE subtitle_files.media_file_id=EXCLUDED.media_file_id`, candidate.ID,
				subtitle.path, subtitle.sub.language, subtitle.sub.forced, subtitle.sub.hearingImpaired, identity.SizeBytes, subtitleCatalogModifiedAt(identity),
				subtitleCatalogBits(identity.Device), subtitleCatalogBits(identity.Inode))
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return fmt.Errorf("%w: sidecar %q has another owner", ErrFailedPrecondition, subtitle.path)
			}
		}
		return nil
	})
}

// Back up only a catalogued sidecar of this video. An untracked file at the
// target is never moved; the journal's exclusive install will reject it.
func (l *Library) transcodeSidecarBackup(ctx context.Context, candidate TranscodeFile, parent *os.Root, path, rel string) (*PublicationBackup, error) {
	var owner int32
	var subtitle SubtitleFile
	var device, inode *int64
	err := l.store.pool.QueryRow(ctx, `SELECT media_file_id,size_bytes,modified_at,device,inode FROM subtitle_files WHERE path=$1`, path).
		Scan(&owner, &subtitle.SizeBytes, &subtitle.ModifiedAt, &device, &inode)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if owner != candidate.ID {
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
	subtitle.Device, subtitle.Inode = subtitleIdentityBits(device), subtitleIdentityBits(inode)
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

func (f TranscodeFile) updateTranscode(ctx context.Context, tx pgx.Tx, path string, size int64, modified time.Time, raw string) error {
	var id int32
	return tx.QueryRow(ctx, `UPDATE media_files SET path=$2,size_bytes=$3,modified_at=$4,media_info=$5 WHERE id=$1 AND path=$6 AND size_bytes=$7 AND modified_at=$8 RETURNING id`, f.ID, path, size, modified.Truncate(time.Microsecond), raw, f.Path, f.size, f.modified).Scan(&id)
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
		return candidate.updateTranscode(ctx, tx, candidate.Path, candidate.size, candidate.modified, string(raw))
	})
}
