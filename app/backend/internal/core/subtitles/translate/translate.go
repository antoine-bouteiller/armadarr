package translate

import (
	"context"
	"errors"
	"slices"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/transcoding"
)

// File translates the cue texts of an already stripped SubRip document.
func File(ctx context.Context, engine Engine, stripped []byte, source, target string) ([]byte, error) {
	cues, err := transcoding.ParseSRT(stripped)
	if err != nil || len(cues) == 0 {
		return nil, errors.New("invalid or empty source SubRip")
	}
	texts := make([]string, len(cues))
	for i, cue := range cues {
		texts[i] = cue.Text
	}
	translated, err := engine.Translate(ctx, source, target, slices.Clone(texts))
	if err != nil {
		return nil, err
	}
	if !usableCues(len(texts), translated) {
		return nil, errors.New("translation returned unusable cue text")
	}
	for i := range cues {
		cues[i].Text = translated[i]
	}
	result := transcoding.FormatSRT(cues)
	if _, err := transcoding.ParseSRT(result); err != nil {
		return nil, errors.New("invalid translated SubRip")
	}
	return result, nil
}
