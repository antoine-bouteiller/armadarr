// Package torznab reads capabilities and RSS items in the Torznab protocol.
package torznab

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// SearchMode describes the search parameters a feed advertises.
type SearchMode struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
}

// Category is an advertised Torznab category and its subcategories.
type Category struct {
	ID       string     `xml:"id,attr"`
	Name     string     `xml:"name,attr"`
	Children []Category `xml:"subcat"`
}

// Capabilities contains the search modes and categories from a caps response.
type Capabilities struct {
	Movie      SearchMode `xml:"searching>movie-search"`
	TV         SearchMode `xml:"searching>tv-search"`
	Categories []Category `xml:"categories>category"`
}

// Item contains the enclosure and extended attributes from a Torznab RSS item.
type Item struct {
	Title, Enclosure, InfoHash, Magnet string
	SizeBytes                          int64
	Seeders, Leechers                  int
	PubDate                            time.Time
}

type feed struct {
	XMLName xml.Name
	Code    string `xml:"code,attr"`
	Channel *struct {
		Items []struct {
			Title      string `xml:"title"`
			PubDate    string `xml:"pubDate"`
			Enclosures []struct {
				URL  string `xml:"url,attr"`
				Type string `xml:"type,attr"`
			} `xml:"enclosure"`
			Attrs []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:"value,attr"`
			} `xml:"attr"`
		} `xml:"item"`
	} `xml:"channel"`
}

// Caps reads a Torznab capabilities response.
func Caps(ctx context.Context, client *http.Client, target *url.URL) (Capabilities, error) {
	body, err := get(ctx, client, target, indexerhttp.ListLimit)
	if err != nil {
		return Capabilities{}, err
	}
	var root struct {
		XMLName xml.Name
		Code    string `xml:"code,attr"`
		Capabilities
	}
	if err := xml.Unmarshal(body, &root); err != nil {
		return Capabilities{}, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	if root.XMLName.Local != "caps" {
		return Capabilities{}, responseError(root.XMLName, root.Code)
	}
	return root.Capabilities, nil
}

// List reads items from a Torznab RSS response.
func List(ctx context.Context, client *http.Client, target *url.URL) ([]Item, error) {
	body, err := get(ctx, client, target, indexerhttp.ListLimit)
	if err != nil {
		return nil, err
	}
	var rss feed
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	if rss.XMLName.Local != "rss" || rss.Channel == nil {
		return nil, responseError(rss.XMLName, rss.Code)
	}
	items := make([]Item, 0, len(rss.Channel.Items))
	for _, raw := range rss.Channel.Items {
		published, _ := mail.ParseDate(strings.TrimSpace(raw.PubDate))
		item := Item{Title: raw.Title, PubDate: published.UTC(), Seeders: -1, Leechers: -1}
		for _, enclosure := range raw.Enclosures {
			if strings.TrimSpace(enclosure.URL) == "" {
				continue
			}
			kind, _, _ := strings.Cut(enclosure.Type, ";")
			kind = strings.TrimSpace(kind)
			if strings.EqualFold(kind, "application/x-bittorrent") {
				item.Enclosure = enclosure.URL
				break
			}
			// Some feeds use a generic binary type or omit the type for torrents.
			if kind == "" || strings.EqualFold(kind, "application/octet-stream") {
				item.Enclosure = enclosure.URL
			}
		}
		for _, attr := range raw.Attrs {
			value := strings.TrimSpace(attr.Value)
			switch strings.ToLower(attr.Name) {
			case "size":
				if size, err := strconv.ParseInt(value, 10, 64); err == nil && size >= 0 {
					item.SizeBytes = size
				}
			case "seeders":
				item.Seeders = peerCount(value)
			case "leechers":
				item.Leechers = peerCount(value)
			case "infohash":
				item.InfoHash = value
			case "magneturl":
				item.Magnet = value
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func responseError(name xml.Name, code string) error {
	if name.Local == "error" && (code == "100" || code == "101" || code == "102") {
		return &indexerhttp.Error{Failure: indexerhttp.Unauthorized}
	}
	return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
}

func peerCount(value string) int {
	count, err := strconv.Atoi(value)
	if err != nil || count < 0 {
		return -1
	}
	return count
}

// Download reads a bounded torrent file without following cross-origin redirects.
func Download(ctx context.Context, client *http.Client, target *url.URL) ([]byte, error) {
	return get(ctx, client, target, indexerhttp.FileLimit)
}

// Enclosure resolves a download URL, which is allowed to carry a credential.
func Enclosure(base *url.URL, raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	target, err := base.Parse(raw)
	if err != nil || !isHTTP(target) {
		return nil
	}
	return target
}

func isHTTP(target *url.URL) bool {
	return (target.Scheme == "http" || target.Scheme == "https") && target.Hostname() != "" && target.User == nil && target.Fragment == "" && target.Opaque == ""
}

// SameOrigin compares the scheme, hostname, and effective port of two HTTP URLs.
func SameOrigin(first, next *url.URL) bool {
	return first.Scheme == next.Scheme && strings.EqualFold(first.Hostname(), next.Hostname()) && port(first) == port(next)
}

func port(target *url.URL) string {
	if p := target.Port(); p != "" {
		return p
	}
	if target.Scheme == "https" {
		return "443"
	}
	return "80"
}

func get(ctx context.Context, client *http.Client, target *url.URL, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	scoped := *client
	scoped.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if !isHTTP(next.URL) || !SameOrigin(req.URL, next.URL) || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		// A relative redirect can omit the key, but still put it in the default Referer.
		next.Header.Del("Referer")
		if client.CheckRedirect != nil {
			if err := client.CheckRedirect(next, via); err != nil {
				return err
			}
			if !isHTTP(next.URL) || !SameOrigin(req.URL, next.URL) {
				return http.ErrUseLastResponse
			}
			next.Header.Del("Referer")
		}
		return nil
	}
	return indexerhttp.Do(&scoped, req, limit)
}
