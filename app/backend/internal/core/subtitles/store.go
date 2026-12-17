package subtitles

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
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

func (o observation) event(ctx context.Context, txn pgx.Tx, event, title string, data historyData) error {
	data.MediaID = o.file.ID
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	movie, series := o.owners()
	_, err = txn.Exec(ctx, `INSERT INTO history(occurred_at,event,movie_id,series_id,episode_id,source_title,data)
 VALUES(now(),$1,nullif($2::int,0),nullif($3::int,0),nullif($4::int,0),$5,$6)`, event, movie, series, o.episodeID, title, string(raw))
	return err
}

func (o observation) block(ctx context.Context, txn pgx.Tx, title string, data historyData) error {
	movie, series := o.owners()
	tag, err := txn.Exec(ctx, `INSERT INTO subtitle_blocklist(provider,provider_subtitle_id,movie_id,series_id,language,title,blocked_at)
 VALUES($1,$2,nullif($3::int,0),nullif($4::int,0),$5,$6,now()) ON CONFLICT DO NOTHING`, data.Provider, data.Upstream, movie, series, data.Language, title)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return o.event(ctx, txn, "subtitle_blocklisted", title, data)
}

func catalogBits(value uint64) int64 { return int64(value) } //nolint:gosec // preserve the unsigned bit pattern in bigint

func (o observation) verdict(ctx context.Context, txn pgx.Tx, sub library.SubtitleFile, generation library.FileIdentity, reason string) error {
	tag, err := txn.Exec(ctx, `UPDATE subtitle_files SET verdict=$2,device=$3,inode=$4,size_bytes=$5,modified_at=$6,origin=$7,
 provider=NULLIF($8,'')::subtitle_provider_kind,provider_subtitle_id=NULLIF($9,'') WHERE id=$1 AND media_file_id=$10`, sub.ID, sub.Verdict, catalogBits(generation.Device), catalogBits(generation.Inode), generation.SizeBytes, time.Unix(0, generation.MTimeNS), sub.Origin, sub.Provider, sub.ProviderSubtitleID, o.file.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errStale
	}
	if sub.Verdict == "invalid" && sub.Provider != "" {
		return o.block(ctx, txn, filepath.Base(sub.Path), historyData{Language: sub.Language, Provider: sub.Provider, Upstream: sub.ProviderSubtitleID, Reason: reason})
	}
	return nil
}
