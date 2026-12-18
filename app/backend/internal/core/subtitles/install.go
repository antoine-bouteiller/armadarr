package subtitles

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/internal/sqlc"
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
	path := sidecarPath(before.file.Path, want)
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
		blocked, err := s.queries.SubtitleBlocked(ctx, sqlc.SubtitleBlockedParams{
			Provider: sqlc.SubtitleProviderKind(row.Provider), ProviderSubtitleID: row.ProviderSubtitleID,
		})
		if err != nil {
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
		queries := s.queries.WithTx(txn)
		id, err := queries.InstallSubtitle(ctx, sqlc.InstallSubtitleParams{
			MediaFileID: before.file.ID, Path: path, Language: sqlc.Language(row.Language), Forced: row.Forced,
			HearingImpaired: row.HearingImpaired, Origin: sqlc.SubtitleOrigin(row.Origin), Verdict: row.Verdict,
			Provider: row.Provider, ProviderSubtitleID: row.ProviderSubtitleID, Device: catalogBits(identity.Device),
			Inode: catalogBits(identity.Inode), SizeBytes: row.SizeBytes, ModifiedAt: row.ModifiedAt,
		})
		if err != nil {
			return err
		}
		row.ID = id
		if pick.translation != nil {
			return before.event(ctx, queries, "subtitle_translated", filepath.Base(path), historyData{Language: want.Language, SourcePath: pick.translation.source.row.Path})
		}
		return before.event(ctx, queries, "subtitle_downloaded", candidate.ReleaseName, historyData{Language: want.Language, Provider: row.Provider, Upstream: row.ProviderSubtitleID})
	})
	return row, err
}
