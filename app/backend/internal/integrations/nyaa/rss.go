// Package nyaa reads the site's RSS feed.
package nyaa

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/url"
	"strconv"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// DefaultURL is the public Nyaa.si RSS mirror.
const DefaultURL = "https://nyaa.si"

// Row is an item in the Nyaa.si RSS feed.
type Row struct {
	Title    string `xml:"title"`
	Link     string `xml:"link"`
	InfoHash string `xml:"infoHash"`
	Size     string `xml:"size"`
	Seeders  string `xml:"seeders"`
	Leechers string `xml:"leechers"`
	PubDate  string `xml:"pubDate"`
}

// List reads Nyaa.si RSS items with the requested terms and filters.
func List(ctx context.Context, client *http.Client, base *url.URL, terms, category string, filter int) ([]Row, error) {
	target := base.JoinPath("/")
	if target.Path == "" {
		target.Path = "/"
	}
	params := target.Query()
	params.Set("page", "rss")
	params.Set("q", terms)
	params.Set("c", category)
	params.Set("f", strconv.Itoa(filter))
	target.RawQuery = params.Encode()
	body, err := get(ctx, client, target, indexerhttp.ListLimit)
	if err != nil {
		return nil, err
	}
	var feed struct {
		XMLName xml.Name `xml:"rss"`
		Channel *struct {
			Items []Row `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil || feed.Channel == nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return feed.Channel.Items, nil
}

// Download reads the torrent file from the RSS link.
func Download(ctx context.Context, client *http.Client, target *url.URL) ([]byte, error) {
	return get(ctx, client, target, indexerhttp.FileLimit)
}

func get(ctx context.Context, client *http.Client, target *url.URL, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return indexerhttp.Do(client, req, limit)
}
