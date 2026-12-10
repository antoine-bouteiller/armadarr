// Package profiles syncs the selected TRaSH guide profiles and reads the resulting profiles.
package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/settings"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/trash"
)

const indexFormat int32 = 2

var (
	// ErrGuideUnavailable reports that both media kinds do not have a current guide index.
	ErrGuideUnavailable = errors.New("TRaSH guide is unavailable")
	// ErrProfileNotFound reports an unknown quality profile ID.
	ErrProfileNotFound = errors.New("quality profile not found")
)

var selectionKey = settings.JSON[Selection]("profiles.trash_sync")

// Summary identifies a synced quality profile and counts its titles.
type Summary struct {
	ID         int32
	TrashID    string
	Name       string
	TitleCount int64
}

// ProfileInUse identifies a deselected profile that a title still uses.
type ProfileInUse struct {
	Summary
	MediaKind parser.MediaKind
}

func (e *ProfileInUse) Error() string {
	return fmt.Sprintf("%s profile %q (%s) is in use", e.MediaKind, e.Name, e.TrashID)
}

// QualityProfile holds the stored ladder, scoring thresholds and scored formats.
type QualityProfile struct {
	Summary
	MediaKind             parser.MediaKind
	Items                 []trash.Item
	Cutoff                string
	UpgradeAllowed        bool
	MinFormatScore        int32
	CutoffFormatScore     int32
	MinUpgradeFormatScore int32
	Formats               []ScoredFormat
}

// ScoredFormat is one format a synced profile scores, including zero scores.
type ScoredFormat struct {
	TrashID string
	Name    string
	Score   int32
}

// Store reads and writes guide-derived data in PostgreSQL.
type Store struct {
	pool     *pgxpool.Pool
	queries  *sqlc.Queries
	settings *settings.Store
}

// NewStore returns the profile store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, queries: sqlc.New(pool), settings: settings.NewStore(pool)}
}

// GetGuide reads the current index for both kinds or returns ErrGuideUnavailable.
func (s *Store) GetGuide(ctx context.Context) (GuideIndex, error) {
	return readGuide(ctx, s.queries)
}

func readGuide(ctx context.Context, queries *sqlc.Queries) (GuideIndex, error) {
	rows, err := queries.ReadGuideIndex(ctx, indexFormat)
	if err != nil {
		return GuideIndex{}, fmt.Errorf("read TRaSH guide index: %w", err)
	}
	if len(rows) != len(mediaKinds) || rows[0].GuideCommit != rows[1].GuideCommit {
		return GuideIndex{}, ErrGuideUnavailable
	}
	index := GuideIndex{Commit: rows[0].GuideCommit}
	for _, row := range rows {
		kind := &index.Movie
		if row.MediaKind == sqlc.MediaKindSeries {
			kind = &index.Series
		}
		if err := json.Unmarshal([]byte(row.Entries), kind); err != nil {
			return GuideIndex{}, fmt.Errorf("decode %s TRaSH guide index: %w", row.MediaKind, err)
		}
	}
	return index, nil
}

func (s *Store) saveGuide(ctx context.Context, commit string, movie, series KindIndex) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		for i, kind := range mediaKinds {
			entries, err := json.Marshal([...]KindIndex{movie, series}[i])
			if err != nil {
				return fmt.Errorf("encode %s TRaSH guide index: %w", kind, err)
			}
			if err := queries.UpsertGuideIndex(ctx, sqlc.UpsertGuideIndexParams{
				MediaKind: sqlc.MediaKind(kind), GuideCommit: commit, Format: indexFormat, Entries: string(entries),
			}); err != nil {
				return fmt.Errorf("write %s TRaSH guide index: %w", kind, err)
			}
		}
		return nil
	})
}

// GetSyncSettings returns the stored selection with defaulted naming keys.
func (s *Store) GetSyncSettings(ctx context.Context) (Selection, error) {
	sel, err := selectionKey.Get(ctx, s.settings)
	if err != nil {
		return Selection{}, err
	}
	return sel.withNamingDefaults(), nil
}

// UpdateSyncSettings validates against the current guide and title usage before saving.
func (s *Store) UpdateSyncSettings(ctx context.Context, sel Selection) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(txn pgx.Tx) error {
		queries := s.queries.WithTx(txn)
		index, err := readGuide(ctx, queries)
		if err != nil {
			return err
		}
		if err := validateSelection(index, sel); err != nil {
			return err
		}
		for i, kind := range mediaKinds {
			profiles := [...]KindSelection{sel.Movie, sel.Series}[i].QualityProfiles
			ids := make([]string, 0, len(profiles))
			for _, profile := range profiles {
				ids = append(ids, profile.TrashID)
			}
			used, err := queries.ListUsedProfilesOutsideSelection(ctx, sqlc.ListUsedProfilesOutsideSelectionParams{
				MediaKind: sqlc.MediaKind(kind), TrashIds: ids,
			})
			if err != nil {
				return fmt.Errorf("read in-use %s profiles: %w", kind, err)
			}
			if len(used) > 0 {
				p := used[0]
				return &ProfileInUse{Summary{p.ID, p.TrashID, p.Name, p.TitleCount}, kind}
			}
		}
		return selectionKey.Set(ctx, s.settings.WithTx(txn), sel)
	})
}

// ListQualityProfiles returns the synced profiles of kind with their title counts.
func (s *Store) ListQualityProfiles(ctx context.Context, kind parser.MediaKind) ([]Summary, error) {
	rows, err := s.queries.ListProfiles(ctx, sqlc.MediaKind(kind))
	if err != nil {
		return nil, fmt.Errorf("list %s quality profiles: %w", kind, err)
	}
	profiles := make([]Summary, 0, len(rows))
	for _, row := range rows {
		profiles = append(profiles, Summary{row.ID, row.TrashID, row.Name, row.TitleCount})
	}
	return profiles, nil
}

// GetQualityProfile returns the profile at id with its ordered items and scored formats.
func (s *Store) GetQualityProfile(ctx context.Context, id int32) (QualityProfile, error) {
	// Read the profile and its scores from one snapshot of the kind's sync transaction.
	var profile QualityProfile
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		row, err := queries.ReadProfile(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrProfileNotFound
		case err != nil:
			return err
		}
		profile = QualityProfile{
			Summary: Summary{row.ID, row.TrashID, row.Name, row.TitleCount}, MediaKind: parser.MediaKind(row.MediaKind),
			Cutoff: row.Cutoff, UpgradeAllowed: row.UpgradeAllowed, MinFormatScore: row.MinFormatScore,
			CutoffFormatScore: row.CutoffFormatScore, MinUpgradeFormatScore: row.MinUpgradeFormatScore,
		}
		if err := json.Unmarshal([]byte(row.Items), &profile.Items); err != nil {
			return fmt.Errorf("decode items: %w", err)
		}
		scores, err := queries.ReadScoredFormats(ctx, id)
		if err != nil {
			return err
		}
		profile.Formats = make([]ScoredFormat, 0, len(scores))
		for _, score := range scores {
			profile.Formats = append(profile.Formats, ScoredFormat{score.TrashID, score.Name, score.Score})
		}
		return nil
	})
	if err != nil {
		return QualityProfile{}, fmt.Errorf("read quality profile %d: %w", id, err)
	}
	return profile, nil
}
