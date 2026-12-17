package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/opensubtitlescom"
)

// OpenSubtitlesDriver opens OpenSubtitles.com sessions.
type OpenSubtitlesDriver struct{}

var _ Driver = OpenSubtitlesDriver{}

// Kind identifies the OpenSubtitles.com provider.
func (OpenSubtitlesDriver) Kind() Kind { return OpenSubtitlesCom }

// MinInterval has no fixed delay; rate limits are handled by the provider domain.
func (OpenSubtitlesDriver) MinInterval() time.Duration { return 0 }

// MediaKinds returns the supported media types.
func (OpenSubtitlesDriver) MediaKinds() []MediaKind { return []MediaKind{Movie, Episode} }

// Open validates a saved configuration without making a request.
func (OpenSubtitlesDriver) Open(rawSettings, rawSecrets json.RawMessage, client *http.Client) (Session, error) {
	settings, ok := decodeSettings(OpenSubtitlesCom, string(rawSettings))
	if !ok {
		return nil, ErrInvalid
	}
	var creds Credentials
	decoder := json.NewDecoder(bytes.NewReader(rawSecrets))
	decoder.DisallowUnknownFields()
	if !json.Valid(rawSecrets) || decoder.Decode(&creds) != nil {
		return nil, ErrInvalid
	}
	api, err := opensubtitlescom.New(client, opensubtitlescom.Credentials(creds))
	if err != nil {
		return nil, ErrInvalid
	}
	return &openSubtitlesSession{api: api, useHash: settings.UseHash}, nil
}

type openSubtitlesSession struct {
	api     *opensubtitlescom.Client
	useHash bool
}

func openSubtitlesQuery(query Query) opensubtitlescom.Query {
	return opensubtitlescom.Query{
		IMDbID: query.IMDbID, TMDBID: query.TMDBID, Year: query.Year,
		IsEpisode: query.MediaKind == Episode, Season: query.Season, Episode: query.Episode,
		Language: query.Language, MovieHash: query.MovieHash,
	}
}

func (s *openSubtitlesSession) Search(ctx context.Context, query Query) ([]Candidate, error) {
	if query.MediaKind != Movie && query.MediaKind != Episode {
		return nil, nil
	}
	if !s.useHash {
		query.MovieHash = ""
	}
	results, err := s.api.Search(ctx, openSubtitlesQuery(query))
	if err != nil {
		return nil, err
	}
	var candidates []Candidate
	for _, result := range results {
		candidates = append(candidates, Candidate{
			ID: strconv.FormatInt(result.FileID, 10), Language: result.Language, Forced: result.Forced,
			HearingImpaired: result.HearingImpaired, ReleaseName: result.Release, HashMatch: result.HashMatch,
		})
	}
	return candidates, nil
}

func (s *openSubtitlesSession) Test(ctx context.Context) error { return s.api.Test(ctx, WithAuth) }
func (s *openSubtitlesSession) Download(ctx context.Context, candidate Candidate) ([]byte, error) {
	fileID, err := strconv.ParseInt(candidate.ID, 10, 64)
	if err != nil || fileID <= 0 {
		return nil, &Error{Failure: InvalidResponse}
	}
	data, reset, err := s.api.Download(ctx, fileID, MaxSubtitleBytes, WithAuth)
	if !reset.IsZero() {
		SetQuotaDeadline(ctx, reset)
	}
	var quota *opensubtitlescom.QuotaError
	if errors.As(err, &quota) {
		return nil, &Error{Failure: QuotaExceeded, QuotaReset: quota.Reset}
	}
	if errors.Is(err, opensubtitlescom.ErrPayload) {
		return nil, &PayloadError{Err: err}
	}
	return data, err
}
