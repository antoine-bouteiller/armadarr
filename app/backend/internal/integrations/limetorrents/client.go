// Package limetorrents reads the site's direct HTML listings and details pages.
package limetorrents

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/internal/sitehtml"
)

// DefaultURL is the built-in mirror.
const DefaultURL = "https://www.limetorrents.fun/"

// The site's origin sometimes stalls until Cloudflare answers 504 after 60 s, while another request
// for the same page usually answers at once. A normal page answers in about 1 s.
const (
	hedgeDelay   = 2500 * time.Millisecond
	replaceDelay = 5 * time.Second
)

// Row is one LimeTorrents table entry.
type Row struct {
	Details string
	Slug    string
	Size    int64
	Seeds   int
	Peers   int
	Added   time.Time
}

var detailsPath = regexp.MustCompile(`/([^/]+)-torrent-[0-9]+\.html$`)

// List reads one search or recent list.
func List(ctx context.Context, client *http.Client, base *url.URL, terms string) ([]Row, error) {
	route := "/latest100"
	if terms != "" {
		route = "/search/all/" + url.PathEscape(terms) + "/date/1/"
	}
	source := sitehtml.PageURL(base, route)
	doc, err := document(ctx, client, source)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var rows []Row
	found := false
	for table := range doc.Descendants() {
		if table.Type != html.ElementNode || table.Data != "table" || !sitehtml.HasClass(table, "table2") {
			continue
		}
		found = true
		for section := range table.ChildNodes() {
			if section.Data != "tbody" {
				continue
			}
			for row := range section.ChildNodes() {
				if row.Data == "tr" && sitehtml.HasAttr(row, "bgcolor") {
					rows = append(rows, readRow(row, source, now))
				}
			}
		}
	}
	if !found {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return rows, nil
}

func readRow(node *html.Node, source *url.URL, now time.Time) Row {
	row := Row{Seeds: -1, Peers: -1}
	cells := sitehtml.Cells(node)
	if len(cells) == 0 {
		return row
	}
	for link := range cells[0].Descendants() {
		if link.Type != html.ElementNode || link.Data != "a" || link.Parent.Data != "div" || !sitehtml.HasClass(link.Parent, "tt-name") {
			continue
		}
		if details := sitehtml.SiteURL(source, sitehtml.Attr(link, "href")); details != nil {
			if match := detailsPath.FindStringSubmatch(details.Path); len(match) == 2 {
				row.Details, row.Slug = details.String(), match[1]
				break
			}
		}
	}
	if len(cells) > 1 {
		age, _, _ := strings.Cut(sitehtml.Text(cells[1]), "-")
		row.Added = sitehtml.Age(now, age)
	}
	if len(cells) > 2 {
		row.Size = sitehtml.Size(sitehtml.Text(cells[2]))
	}
	for _, cell := range cells {
		if sitehtml.HasClass(cell, "tdseed") {
			row.Seeds = sitehtml.Count(sitehtml.Text(cell))
		}
		if sitehtml.HasClass(cell, "tdleech") {
			row.Peers = sitehtml.Count(sitehtml.Text(cell))
		}
	}
	return row
}

// DownloadLinks lists the site-supported download alternatives.
type DownloadLinks struct {
	Magnet    string
	ITorrents *url.URL
}

// Details reads download links from a same-origin details page.
func Details(ctx context.Context, client *http.Client, base *url.URL, link string) (DownloadLinks, error) {
	source := sitehtml.SiteURL(base, link)
	if source == nil || !detailsPath.MatchString(source.Path) {
		return DownloadLinks{}, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	doc, err := document(ctx, client, source)
	if err != nil {
		return DownloadLinks{}, err
	}
	var links DownloadLinks
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" || !sitehtml.HasClass(node, "csprite_dltorrent") {
			continue
		}
		href := sitehtml.Attr(node, "href")
		target, err := url.Parse(href)
		if err != nil {
			continue
		}
		if target.Scheme == "magnet" && target.Host == "" && target.Query().Get("xt") != "" {
			links.Magnet = href
			break
		}
		if links.ITorrents == nil {
			links.ITorrents = itorrentsURL(target)
		}
	}
	return links, nil
}

func itorrentsURL(target *url.URL) *url.URL {
	if target.User != nil || (target.Scheme != "" && target.Scheme != "http" && target.Scheme != "https") {
		return nil
	}
	switch strings.ToLower(target.Host) {
	case "itorrents.org", "itorrents.net", "itorrents.net:443":
		target.Scheme, target.Host = "https", "itorrents.net"
		source, _ := indexerhttp.URL(target.String())
		return source
	default:
		return nil
	}
}

// Download reads a bounded file from iTorrents.
func Download(ctx context.Context, client *http.Client, source *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return sitehtml.Read(client, req, indexerhttp.FileLimit)
}

// document requests a page up to three times and returns the first success. A second request
// starts at hedgeDelay. At replaceDelay the first is cancelled and a third starts, so at most two
// are in flight. A failure is returned once none is in flight.
func document(ctx context.Context, client *http.Client, source *url.URL) (*html.Node, error) {
	type result struct {
		attempt int
		doc     *html.Node
		err     error
	}
	results := make(chan result, 3)
	var cancels []context.CancelFunc
	var live [3]bool
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()
	start := func() {
		attempt := len(cancels)
		attemptCtx, cancel := context.WithCancel(ctx)
		cancels = append(cancels, cancel)
		live[attempt] = true
		go func() {
			doc, err := get(attemptCtx, client, source)
			results <- result{attempt, doc, err}
		}()
	}
	start()
	hedge := time.NewTimer(hedgeDelay)
	defer hedge.Stop()
	replace := time.NewTimer(replaceDelay)
	defer replace.Stop()
	for {
		select {
		case <-hedge.C:
			start()
		case <-replace.C:
			if live[0] {
				cancels[0]()
				live[0] = false
			}
			start()
		case done := <-results:
			if done.err == nil {
				return done.doc, nil
			}
			if !live[done.attempt] {
				continue
			}
			live[done.attempt] = false
			if !slices.Contains(live[:], true) {
				return nil, done.err
			}
		}
	}
}

func get(ctx context.Context, client *http.Client, source *url.URL) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return sitehtml.Document(client, req)
}
