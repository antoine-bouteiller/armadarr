// Package knaben calls the public Knaben JSON API.
package knaben

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

const endpoint = "https://api.knaben.org/v1"

// Hit is one row from the Knaben API.
type Hit struct {
	Title     string `json:"title"`
	Hash      string `json:"hash"`
	Link      string `json:"link"`
	TrackerID string `json:"trackerId"`
	MagnetURL string `json:"magnetUrl"`
	Bytes     int64  `json:"bytes"`
	Seeders   *int   `json:"seeders"`
	Peers     *int   `json:"peers"`
	Date      string `json:"date"`
}

// List posts one search or recent list request.
func List(ctx context.Context, client *http.Client, terms string, categories []int) ([]Hit, error) {
	payload := struct {
		OrderBy        string `json:"order_by"`
		OrderDirection string `json:"order_direction"`
		From           int    `json:"from"`
		Size           int    `json:"size"`
		HideUnsafe     bool   `json:"hide_unsafe"`
		SearchType     string `json:"search_type,omitempty"`
		SearchField    string `json:"search_field,omitempty"`
		Query          string `json:"query,omitempty"`
		Categories     []int  `json:"categories,omitempty"`
	}{OrderBy: "date", OrderDirection: "desc", Size: 100, HideUnsafe: true, Categories: categories}
	if terms != "" {
		payload.SearchType, payload.SearchField, payload.Query = "100%", "title", terms
	}
	body, _ := json.Marshal(payload) // Only strings, integers and a boolean.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	body, err = indexerhttp.Do(client, req, indexerhttp.ListLimit)
	if err != nil {
		return nil, err
	}
	var page struct {
		Hits []json.RawMessage `json:"hits"`
	}
	if err := json.Unmarshal(body, &page); err != nil || page.Hits == nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	hits := make([]Hit, 0, len(page.Hits))
	for _, raw := range page.Hits {
		var hit Hit
		if err := json.Unmarshal(raw, &hit); err == nil {
			hits = append(hits, hit)
		}
	}
	return hits, nil
}

// Download reads a bounded torrent file from the hit source.
func Download(ctx context.Context, client *http.Client, source *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return indexerhttp.Do(client, req, indexerhttp.FileLimit)
}
