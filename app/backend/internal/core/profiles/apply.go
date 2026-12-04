package profiles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/parser"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/profiles/internal/sqlc"
)

func (s *Store) applyKind(ctx context.Context, kind parser.MediaKind, plan kindPlan) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		mediaKind := sqlc.MediaKind(kind)
		profiles, err := queries.ListStoredProfiles(ctx, mediaKind)
		if err != nil {
			return fmt.Errorf("read existing profiles: %w", err)
		}
		for _, row := range profiles {
			if _, keep := plan.profiles[row.TrashID]; !keep {
				if err := queries.DeleteProfile(ctx, row.ID); err != nil {
					var pgerr *pgconn.PgError
					if errors.As(err, &pgerr) && pgerr.Code == "23503" {
						return &ProfileInUse{Summary: Summary{ID: row.ID, TrashID: row.TrashID, Name: row.Name}, MediaKind: kind}
					}
					return fmt.Errorf("delete profile %q: %w", row.TrashID, err)
				}
			}
		}
		formatKeys := sortedKeys(plan.formats)
		sizeKeys := sortedKeys(plan.sizes)
		if err := queries.DeleteFormatsOutsideSelection(ctx, sqlc.DeleteFormatsOutsideSelectionParams{MediaKind: mediaKind, TrashIds: formatKeys}); err != nil {
			return fmt.Errorf("delete unused custom formats: %w", err)
		}
		if err := queries.DeleteSizesOutsideSelection(ctx, sqlc.DeleteSizesOutsideSelectionParams{MediaKind: mediaKind, Qualities: sizeKeys}); err != nil {
			return fmt.Errorf("delete unused quality sizes: %w", err)
		}

		// Move all changing names out of the way before applying any final names, so a swap
		// or rename chain can keep their ids and still satisfy UNIQUE (media_kind, name).
		for _, row := range profiles {
			if profile, keep := plan.profiles[row.TrashID]; keep && profile.guide.Name != row.Name {
				if err := queries.MoveProfileName(ctx, row.ID); err != nil {
					return fmt.Errorf("move profile name %q: %w", row.Name, err)
				}
			}
		}
		formats, err := queries.ListStoredFormats(ctx, mediaKind)
		if err != nil {
			return fmt.Errorf("read existing custom formats: %w", err)
		}
		for _, row := range formats {
			if plan.formats[row.TrashID].Name != row.Name {
				if err := queries.MoveFormatName(ctx, row.ID); err != nil {
					return fmt.Errorf("move format name %q: %w", row.Name, err)
				}
			}
		}
		for _, trashID := range formatKeys {
			format := plan.formats[trashID]
			if err := queries.UpsertFormat(ctx, sqlc.UpsertFormatParams{
				MediaKind: mediaKind, TrashID: trashID, Name: format.Name,
				IncludeInRename: format.IncludeInRename, Specifications: string(format.Specifications),
			}); err != nil {
				return fmt.Errorf("write custom format %q: %w", trashID, err)
			}
		}
		for _, trashID := range sortedKeys(plan.profiles) {
			if err := upsertProfile(ctx, queries, mediaKind, trashID, plan.profiles[trashID]); err != nil {
				return fmt.Errorf("write profile %q: %w", trashID, err)
			}
		}
		formats, err = queries.ListStoredFormats(ctx, mediaKind)
		if err != nil {
			return fmt.Errorf("read custom format ids: %w", err)
		}
		formatIDs := make(map[string]int32, len(formats))
		for _, row := range formats {
			formatIDs[row.TrashID] = row.ID
		}
		profiles, err = queries.ListStoredProfiles(ctx, mediaKind)
		if err != nil {
			return fmt.Errorf("read profile ids: %w", err)
		}
		for _, row := range profiles {
			if err := applyScores(ctx, queries, row.ID, plan.profiles[row.TrashID].scores, formatIDs); err != nil {
				return fmt.Errorf("write scores for profile %q: %w", row.TrashID, err)
			}
		}
		for _, name := range sizeKeys {
			size := plan.sizes[name]
			if err := queries.UpsertSize(ctx, sqlc.UpsertSizeParams{
				MediaKind: mediaKind, Quality: sqlc.Quality(name), MinSize: size.Min, PreferredSize: size.Preferred, MaxSize: size.Max,
			}); err != nil {
				return fmt.Errorf("write size for %q: %w", name, err)
			}
		}
		return nil
	})
}

func upsertProfile(ctx context.Context, queries *sqlc.Queries, kind sqlc.MediaKind, trashID string, profile plannedProfile) error {
	guide, selected := profile.guide, profile.selected
	items, err := json.Marshal(guide.Items)
	if err != nil {
		return fmt.Errorf("encode profile items: %w", err)
	}
	params := sqlc.UpsertProfileParams{
		MediaKind: kind, TrashID: trashID, Name: guide.Name, Cutoff: guide.Cutoff, Items: string(items),
		UpgradeAllowed: valueOr(selected.UpgradeAllowed, guide.UpgradeAllowed),
	}
	for _, score := range []struct {
		out      *int32
		override *int32
		value    int
	}{
		{&params.MinFormatScore, selected.MinFormatScore, guide.MinFormatScore},
		{&params.CutoffFormatScore, selected.CutoffFormatScore, guide.CutoffFormatScore},
		{&params.MinUpgradeFormatScore, selected.MinUpgradeFormatScore, guide.MinUpgradeFormatScore},
	} {
		if score.override != nil {
			*score.out = *score.override
			continue
		}
		*score.out, err = scoreInt32(score.value)
		if err != nil {
			return err
		}
	}
	return queries.UpsertProfile(ctx, params)
}

func applyScores(ctx context.Context, queries *sqlc.Queries, id int32, scores map[string]int, formatIDs map[string]int32) error {
	keys := sortedKeys(scores)
	ids := make([]int32, 0, len(keys))
	for _, key := range keys {
		ids = append(ids, formatIDs[key])
	}
	if err := queries.DeleteScoresOutsideSelection(ctx, sqlc.DeleteScoresOutsideSelectionParams{QualityProfileID: id, FormatIds: ids}); err != nil {
		return fmt.Errorf("delete unused scores: %w", err)
	}
	for _, key := range keys {
		score, err := scoreInt32(scores[key])
		if err != nil {
			return fmt.Errorf("format %q: %w", key, err)
		}
		if err := queries.UpsertScore(ctx, sqlc.UpsertScoreParams{QualityProfileID: id, CustomFormatID: formatIDs[key], Score: score}); err != nil {
			return fmt.Errorf("write score for %q: %w", key, err)
		}
	}
	return nil
}

// Always pass a non-nil slice for array parameters, even when the plan is empty.
func sortedKeys[V any](m map[string]V) []string {
	keys := slices.Sorted(maps.Keys(m))
	if keys == nil {
		return []string{}
	}
	return keys
}

func scoreInt32(score int) (int32, error) {
	if score < math.MinInt32 || score > math.MaxInt32 {
		return 0, fmt.Errorf("guide score %d is outside the database integer range", score)
	}
	return int32(score), nil
}
