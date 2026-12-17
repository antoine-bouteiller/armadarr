package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/gestdown"
)

// GestdownDriver adapts the anonymous Subvault API.
type GestdownDriver struct{}

var _ Driver = GestdownDriver{}

// Kind identifies the Subvault provider.
func (GestdownDriver) Kind() Kind { return Gestdown }

// MinInterval has no provider-qualified value; the domain handles Retry-After and backoff.
func (GestdownDriver) MinInterval() time.Duration { return 0 }

// MediaKinds returns the supported media types.
func (GestdownDriver) MediaKinds() []MediaKind { return []MediaKind{Episode} }

// Open validates the anonymous account configuration without making a request.
func (GestdownDriver) Open(settings, secrets json.RawMessage, client *http.Client) (Session, error) {
	if _, valid := decodeSettings(Gestdown, string(settings)); !valid || len(secrets) != 0 || client == nil {
		return nil, ErrInvalid
	}
	return gestdownSession{client: gestdown.New(client)}, nil
}

type gestdownSession struct {
	client *gestdown.Client
}

func (s gestdownSession) Test(ctx context.Context) error { return s.client.Test(ctx) }

func (s gestdownSession) Search(ctx context.Context, query Query) ([]Candidate, error) {
	if query.MediaKind != Episode || query.Forced {
		return nil, nil
	}
	matches, err := s.client.SearchEpisode(ctx, query.TVDBID, query.Season, query.Episode, query.Language)
	if err != nil {
		return nil, err
	}
	var candidates []Candidate
	for _, match := range matches {
		candidates = append(candidates, Candidate{
			ID: match.ID, Language: match.Language, HearingImpaired: match.HearingImpaired,
			ReleaseName: match.Version, DownloadURI: match.DownloadURI,
		})
	}
	return candidates, nil
}

func (s gestdownSession) Download(ctx context.Context, candidate Candidate) ([]byte, error) {
	body, err := s.client.Download(ctx, candidate.DownloadURI, MaxSubtitleBytes)
	if errors.Is(err, gestdown.ErrPayload) {
		return nil, &PayloadError{}
	}
	return body, err
}
