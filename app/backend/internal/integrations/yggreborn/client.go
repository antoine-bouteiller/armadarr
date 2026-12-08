// Package yggreborn reads the site's private Torznab-style feed.
package yggreborn

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/torznab"
)

var (
	api     = url.URL{Scheme: "https", Host: "api.yggreborn.org", Path: "/api"}
	website = url.URL{Scheme: "https", Host: "www.yggreborn.org"}
)

// Row is a private YggReborn search result with a torrent enclosure.
type Row struct {
	Title, Enclosure, InfoHash string
	SizeBytes                  int64
	Seeders, Leechers          int
	PubDate                    time.Time
}

// List reads the YggReborn API results for the requested category and terms.
func List(ctx context.Context, client *http.Client, passkey, category, terms string) ([]Row, error) {
	target := api
	params := url.Values{"t": {"search"}, "apikey": {passkey}, "cat": {category}}
	if terms != "" {
		params.Set("q", terms)
	}
	target.RawQuery = params.Encode()
	items, err := torznab.List(ctx, client, &target)
	if err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(items))
	for _, item := range items {
		rows = append(rows, Row{Title: item.Title, Enclosure: item.Enclosure, InfoHash: item.InfoHash, SizeBytes: item.SizeBytes, Seeders: item.Seeders, Leechers: item.Leechers, PubDate: item.PubDate})
	}
	return rows, nil
}

// Enclosure only accepts downloads on the API or official website. The URL can carry the passkey.
func Enclosure(raw string) *url.URL {
	target := torznab.Enclosure(&api, raw)
	if target == nil || (!torznab.SameOrigin(&api, target) && !torznab.SameOrigin(&website, target)) {
		return nil
	}
	return target
}

// Download fetches an enclosure from a trusted YggReborn origin.
func Download(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	target := Enclosure(raw)
	if target == nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return torznab.Download(ctx, client, target)
}
