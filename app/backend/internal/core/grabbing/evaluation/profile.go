package evaluation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/grabbing/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

// Profile is a read-only snapshot of synced profile rules for one evaluation batch.
type Profile struct {
	kind                  parser.MediaKind
	qualities             map[string]ladderQuality
	cutoffRank            int
	upgrades              bool
	minScore              int32
	cutoffScore           int32
	minUpgradeFormatScore int32
	formats               []format
	sizes                 map[string]sizeDefinition
}

type ladderQuality struct {
	rank    int
	allowed bool
}

type sizeDefinition struct {
	min       float64
	preferred *float64
	max       *float64
}

// LoadProfile reads the current synced ladder, scored specifications and size definitions. It
// reads all three from one snapshot of the kind's sync transaction, not from the guide index.
func LoadProfile(ctx context.Context, pool *pgxpool.Pool, id int32) (*Profile, error) {
	profile := &Profile{}
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(txn pgx.Tx) error {
		queries := sqlc.New(txn)
		row, err := queries.EvaluationProfile(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return profiles.ErrProfileNotFound
		}
		if err != nil {
			return err
		}
		profile.kind = parser.MediaKind(row.MediaKind)
		profile.upgrades = row.UpgradeAllowed
		profile.minScore = row.MinFormatScore
		profile.cutoffScore = row.CutoffFormatScore
		profile.minUpgradeFormatScore = row.MinUpgradeFormatScore
		if err := profile.loadLadder(row.Items, row.Cutoff); err != nil {
			return err
		}
		if err := profile.readFormats(ctx, queries, id); err != nil {
			return fmt.Errorf("read scored formats: %w", err)
		}
		if err := profile.readSizes(ctx, queries); err != nil {
			return fmt.Errorf("read size definitions: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read grabbing profile %d: %w", id, err)
	}
	return profile, nil
}

func (p *Profile) loadLadder(raw, cutoff string) error {
	var items []trash.Item
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return fmt.Errorf("decode quality ladder: %w", err)
	}
	p.qualities = make(map[string]ladderQuality, len(items))
	for i, item := range items {
		quality := ladderQuality{rank: len(items) - i, allowed: item.Allowed}
		if item.Name == cutoff {
			p.cutoffRank = quality.rank
		}
		if len(item.Items) == 0 {
			p.qualities[item.Name] = quality
		}
		for _, name := range item.Items {
			p.qualities[name] = quality
		}
	}
	return nil
}

func (p *Profile) readFormats(ctx context.Context, queries *sqlc.Queries, profileID int32) error {
	rows, err := queries.EvaluationFormats(ctx, profileID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		f, err := decodeFormat(p.kind, row.Name, row.Score, row.Specifications)
		if err != nil {
			return fmt.Errorf("decode format %q: %w", row.Name, err)
		}
		f.includeInRename = row.IncludeInRename
		p.formats = append(p.formats, f)
	}
	return nil
}

func (p *Profile) readSizes(ctx context.Context, queries *sqlc.Queries) error {
	rows, err := queries.EvaluationSizes(ctx, sqlc.MediaKind(p.kind))
	if err != nil {
		return err
	}
	p.sizes = make(map[string]sizeDefinition, len(rows))
	for _, row := range rows {
		p.sizes[string(row.Quality)] = sizeDefinition{min: row.MinSize, preferred: row.PreferredSize, max: row.MaxSize}
	}
	return nil
}
