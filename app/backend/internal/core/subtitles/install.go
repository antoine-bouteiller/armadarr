package subtitles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
)

func (o observation) destination(path string) (*library.FileIdentity, error) {
	for _, row := range o.file.Subtitles {
		if row.Path != path {
			continue
		}
		if row.Verdict != "invalid" || row.Generation == nil {
			return nil, errStale
		}
		return row.Generation, o.confirm(row, *row.Generation)
	}
	file, _, err := o.root.OpenSubtitleInput(o.title.Path, o.file.Path, path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		_ = file.Close()
	}
	return nil, errors.Join(errStale, err)
}

func (s *Service) install(ctx context.Context, before observation, want Want, pick choice) (library.SubtitleFile, error) {
	if len(pick.result.SRT) == 0 {
		return library.SubtitleFile{}, errors.New("cannot install an empty subtitle")
	}
	path := strings.TrimSuffix(before.file.Path, filepath.Ext(before.file.Path)) + "." + want.Language
	if want.Forced {
		path += ".forced"
	}
	path += ".srt"
	candidate := pick.candidate
	row := library.SubtitleFile{
		Path: path, Format: "subrip", Language: want.Language, Forced: want.Forced,
		HearingImpaired: want.Forced && candidate.HearingImpaired, Verdict: string(pick.result.Verdict),
		Origin: "provider", Provider: string(candidate.Kind), ProviderSubtitleID: candidate.ID,
	}
	if pick.translation != nil {
		row.Origin = "translated"
	}
	change := issueChange{sidecar: path, reason: pick.result.Reason}
	err := s.publish(ctx, before, path, pick.result.SRT, change, func(current observation) (*library.FileIdentity, error) {
		if !slices.Contains(current.missing, want) {
			return nil, errStale
		}
		if pick.translation != nil {
			if err := s.recheckTranslation(ctx, current, want, pick.translation); err != nil {
				return nil, err
			}
			return current.destination(path)
		}
		var blocked bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM subtitle_blocklist WHERE provider=$1 AND provider_subtitle_id=$2)`, row.Provider, row.ProviderSubtitleID).Scan(&blocked); err != nil {
			return nil, err
		}
		if blocked {
			return nil, errStale
		}
		return current.destination(path)
	}, func(txn pgx.Tx, identity library.FileIdentity) error {
		row.Generation = &identity
		row.Device, row.Inode = &identity.Device, &identity.Inode
		row.SizeBytes = identity.SizeBytes
		row.ModifiedAt = time.Unix(0, identity.MTimeNS).Truncate(time.Microsecond)
		err := txn.QueryRow(ctx, `INSERT INTO subtitle_files(media_file_id,path,language,forced,hearing_impaired,origin,verdict,provider,provider_subtitle_id,device,inode,size_bytes,modified_at,added_at)
   VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')::subtitle_verdict,NULLIF($8,'')::subtitle_provider_kind,NULLIF($9,''),$10,$11,$12,$13,now())
   ON CONFLICT (path) DO UPDATE SET language=excluded.language, forced=excluded.forced, hearing_impaired=excluded.hearing_impaired,
    origin=excluded.origin, verdict=excluded.verdict, provider=excluded.provider, provider_subtitle_id=excluded.provider_subtitle_id,
    device=excluded.device,inode=excluded.inode,size_bytes=excluded.size_bytes,modified_at=excluded.modified_at,added_at=excluded.added_at
   WHERE subtitle_files.media_file_id=excluded.media_file_id AND subtitle_files.verdict='invalid' RETURNING id`, before.file.ID, path, row.Language, row.Forced, row.HearingImpaired, row.Origin, row.Verdict, row.Provider, row.ProviderSubtitleID, catalogBits(identity.Device), catalogBits(identity.Inode), row.SizeBytes, row.ModifiedAt).Scan(&row.ID)
		if err != nil {
			return err
		}
		if pick.translation != nil {
			return before.event(ctx, txn, "subtitle_translated", filepath.Base(path), historyData{Language: want.Language, SourcePath: pick.translation.source.row.Path})
		}
		return before.event(ctx, txn, "subtitle_downloaded", candidate.ReleaseName, historyData{Language: want.Language, Provider: row.Provider, Upstream: row.ProviderSubtitleID})
	})
	return row, err
}
