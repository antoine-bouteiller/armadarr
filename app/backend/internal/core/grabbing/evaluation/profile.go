package evaluation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
		var items, cutoff string
		err := txn.QueryRow(ctx, `SELECT media_kind, items, cutoff, upgrade_allowed,
			min_format_score, cutoff_format_score, min_upgrade_format_score
			FROM quality_profiles WHERE id = $1`, id).Scan(&profile.kind, &items, &cutoff, &profile.upgrades,
			&profile.minScore, &profile.cutoffScore, &profile.minUpgradeFormatScore)
		if errors.Is(err, pgx.ErrNoRows) {
			return profiles.ErrProfileNotFound
		}
		if err != nil {
			return err
		}
		if err := profile.loadLadder(items, cutoff); err != nil {
			return err
		}
		if err := profile.readFormats(ctx, txn, id); err != nil {
			return fmt.Errorf("read scored formats: %w", err)
		}
		if err := profile.readSizes(ctx, txn); err != nil {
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

func (p *Profile) readFormats(ctx context.Context, tx pgx.Tx, profileID int32) error {
	rows, err := tx.Query(ctx, `SELECT f.name, s.score, f.specifications, f.include_in_rename
		FROM quality_profile_scores s
		JOIN custom_formats f ON f.id = s.custom_format_id
		WHERE s.quality_profile_id = $1 ORDER BY f.name, f.trash_id`, profileID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, raw string
		var value int32
		var includeInRename bool
		if err := rows.Scan(&name, &value, &raw, &includeInRename); err != nil {
			return err
		}
		f, err := decodeFormat(p.kind, name, value, raw)
		if err != nil {
			return fmt.Errorf("decode format %q: %w", name, err)
		}
		f.includeInRename = includeInRename
		p.formats = append(p.formats, f)
	}
	return rows.Err()
}

func (p *Profile) readSizes(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT quality, min_size, preferred_size, max_size
		FROM quality_definitions WHERE media_kind = $1`, p.kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.sizes = make(map[string]sizeDefinition)
	for rows.Next() {
		var quality string
		var size sizeDefinition
		if err := rows.Scan(&quality, &size.min, &size.preferred, &size.max); err != nil {
			return err
		}
		p.sizes[quality] = size
	}
	return rows.Err()
}
