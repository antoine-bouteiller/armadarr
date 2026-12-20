package plex

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/library"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/plex/internal/sqlc"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/tasks"
	pms "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/plex"
)

type partRef struct{ key, id string }

func (r *run) streams(ctx context.Context, title library.TitleFiles, row item, found pms.Item, files []library.TitleFile) error {
	streamOnly := found.RatingKey == ""
	var items []pms.Item
	var err error
	if title.Kind == library.MediaSeries {
		items, err = r.client.ListEpisodes(ctx, r.ClientIdentifier, r.Server.Token, row.RatingKey)
	} else {
		if found.RatingKey == "" {
			found, err = r.client.ReadItem(ctx, r.ClientIdentifier, r.Server.Token, row.RatingKey)
		}
		items = []pms.Item{found}
	}
	if statusCode(err) == 404 {
		row.CheckedAt = nil
		return r.saveItem(ctx, row, nil, true, failed("plex", err))
	}
	if err != nil {
		return r.reconcile(ctx, row.scope(), failed("plex", err))
	}
	if streamOnly {
		// A previous part listing can have failed without a pending metadata lookup.
		if err := r.reconcile(ctx, row.scope(), nil); err != nil {
			return err
		}
	}
	byPath := make(map[string]partRef)
	for _, entry := range items {
		for _, media := range entry.Media {
			for _, part := range media.Parts {
				byPath[part.File] = partRef{entry.RatingKey, part.ID}
			}
		}
	}
	for _, file := range files {
		if err := r.syncFile(ctx, file, row.LanguageOverride, title.OriginalLanguage, byPath[file.Path]); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) syncFile(ctx context.Context, file library.TitleFile, native, audio string, ref partRef) error {
	part := sqlc.SavePartParams{MediaFileID: file.ID, Path: file.Path, SizeBytes: file.SizeBytes, ModifiedAt: file.ModifiedAt, CheckedAt: r.now, PartID: ref.id}
	scope := fileScope(file.ID)
	var issues []tasks.Issue
	if ref.id == "" {
		if r.now.Sub(file.AddedAt) > 24*time.Hour {
			issues = missing(file.Path, file.Path)
		}
	} else {
		part.AudioLanguage = audio
		part.NativeLanguage = native
		absent, err := r.selectStreams(ctx, ref, audio, native)
		if err != nil {
			return r.reconcile(ctx, scope, failed(file.Path, err))
		}
		if absent {
			issues = []tasks.Issue{{Subject: file.Path, Reason: "plex_audio_missing", Params: map[string]string{"language": audio}}}
		}
	}
	return r.store.apply(ctx, r.config, func(tx pgx.Tx) error {
		if err := sqlc.New(tx).SavePart(ctx, part); err != nil {
			return err
		}
		return r.store.issues.ReconcileIn(ctx, tx, scope, issues)
	})
}

func (r *run) selectStreams(ctx context.Context, ref partRef, audio, native string) (bool, error) {
	token := r.User.Token
	if token == "" {
		token = r.Server.Token
	}
	entry, err := r.client.ReadStreams(ctx, r.ClientIdentifier, token, ref.key)
	if err != nil {
		return false, err
	}
	for _, media := range entry.Media {
		for _, part := range media.Parts {
			if part.ID != ref.id {
				continue
			}
			a, s, missingAudio := selections(part.Streams, audio, native)
			if a != "" || s != "" {
				err = r.client.SetStreams(ctx, r.ClientIdentifier, token, ref.id, a, s)
			}
			return missingAudio, err
		}
	}
	return false, errors.New("plex: stream response omitted the requested part")
}

func selections(streams []pms.Stream, audio, native string) (string, string, bool) {
	var wantedAudio, wantedSubtitle, selectedAudio, selectedSubtitle string
	count := 0
	for _, stream := range streams {
		lang := library.NormalizeLanguage(stream.LanguageCode)
		switch stream.StreamType {
		case 2:
			count++
			if stream.Selected {
				selectedAudio = stream.ID
			}
			if wantedAudio == "" && lang == audio {
				wantedAudio = stream.ID
			}
		case 3:
			if stream.Selected {
				selectedSubtitle = stream.ID
			}
			if native != "" && wantedSubtitle == "" && stream.Forced && lang == native {
				wantedSubtitle = stream.ID
			}
		}
	}
	missingAudio := wantedAudio == "" && count > 1
	if wantedAudio == selectedAudio {
		wantedAudio = ""
	}
	if native == "" || wantedSubtitle == selectedSubtitle {
		wantedSubtitle = ""
	} else if wantedSubtitle == "" {
		wantedSubtitle = "0"
	}
	return wantedAudio, wantedSubtitle, missingAudio
}
