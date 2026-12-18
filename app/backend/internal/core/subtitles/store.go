package subtitles

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/subtitles/internal/sqlc"
)

type historyData struct {
	MediaID    int32  `json:"media_file_id"`
	Language   string `json:"language"`
	Provider   string `json:"provider,omitempty"`
	Upstream   string `json:"provider_subtitle_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
}

func (o observation) owners() (movie, series int32) {
	if o.Kind == library.MediaMovie {
		return o.ID, 0
	}
	return 0, o.ID
}

func (o observation) event(ctx context.Context, queries *sqlc.Queries, event, title string, data historyData) error {
	data.MediaID = o.file.ID
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	movie, series := o.owners()
	return queries.InsertHistoryEvent(ctx, sqlc.InsertHistoryEventParams{
		Event: sqlc.HistoryEvent(event), MovieID: movie, SeriesID: series, EpisodeID: o.episodeID, SourceTitle: title, Data: string(raw),
	})
}

func (o observation) block(ctx context.Context, queries *sqlc.Queries, title string, data historyData) error {
	movie, series := o.owners()
	rows, err := queries.InsertBlocklistEntry(ctx, sqlc.InsertBlocklistEntryParams{
		Provider: sqlc.SubtitleProviderKind(data.Provider), ProviderSubtitleID: data.Upstream,
		MovieID: movie, SeriesID: series, Language: sqlc.Language(data.Language), Title: title,
	})
	if err != nil || rows == 0 {
		return err
	}
	return o.event(ctx, queries, "subtitle_blocklisted", title, data)
}

func catalogBits(value uint64) int64 { return int64(value) } //nolint:gosec // preserve the unsigned bit pattern in bigint

func (o observation) verdict(ctx context.Context, queries *sqlc.Queries, sub library.SubtitleFile, generation library.FileIdentity, reason string) error {
	rows, err := queries.UpdateSubtitleVerdict(ctx, sqlc.UpdateSubtitleVerdictParams{
		ID: sub.ID, MediaFileID: o.file.ID, Verdict: sqlc.SubtitleVerdict(sub.Verdict), Device: catalogBits(generation.Device),
		Inode: catalogBits(generation.Inode), SizeBytes: generation.SizeBytes, ModifiedAt: time.Unix(0, generation.MTimeNS),
		Origin: sqlc.SubtitleOrigin(sub.Origin), Provider: sub.Provider, ProviderSubtitleID: sub.ProviderSubtitleID,
	})
	if err != nil {
		return err
	}
	if rows != 1 {
		return errStale
	}
	if sub.Verdict == "invalid" && sub.Provider != "" {
		return o.block(ctx, queries, filepath.Base(sub.Path), historyData{Language: sub.Language, Provider: sub.Provider, Upstream: sub.ProviderSubtitleID, Reason: reason})
	}
	return nil
}
