// Package eztv reads the site's direct HTML listings.
package eztv

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/internal/sitehtml"
)

// DefaultURL is the built-in mirror.
const DefaultURL = "https://eztvx.to/"

// Row is one EZTV table entry.
type Row struct {
	Title, Magnet, Details string
	Size                   int64
	Seeds                  int
	Uploaded               time.Time
}

// List reads one search or recent list.
func List(ctx context.Context, client *http.Client, base *url.URL, terms string) ([]Row, error) {
	route := "/home"
	if terms != "" {
		terms = strings.NewReplacer("-", "", " ", "-", "&", "").Replace(terms)
		route = "/search/" + url.PathEscape(terms)
	}
	source := sitehtml.PageURL(base, route)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	// The public site's preferences enable download links in the listing layout.
	req.Header.Set("Cookie", "sort_no=100; q_filter=all; q_filter_web=on; q_filter_reality=on; q_filter_x265=on; layout=def_wlinks")
	doc, err := sitehtml.Document(client, req)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var rows []Row
	found := false
	for table := range doc.Descendants() {
		if table.Type != html.ElementNode || table.Data != "table" || !sitehtml.HasClass(table, "forum_header_border") {
			continue
		}
		heading := sitehtml.Text(table)
		if !strings.Contains(heading, "Latest") && !strings.Contains(heading, "Releases") {
			continue
		}
		found = true
		for section := range table.ChildNodes() {
			if section.Data != "tbody" {
				continue
			}
			for row := range section.ChildNodes() {
				if row.Data == "tr" && sitehtml.Attr(row, "name") == "hover" && sitehtml.HasClass(row, "forum_header_border") {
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
	row := Row{Seeds: -1}
	cells := sitehtml.Cells(node)
	if len(cells) < 3 {
		return row
	}
	for link := range cells[1].Descendants() {
		if link.Type == html.ElementNode && link.Data == "a" {
			row.Title = sitehtml.Attr(link, "title")
			if details := sitehtml.SiteURL(source, sitehtml.Attr(link, "href")); details != nil {
				row.Details = details.String()
			}
			break
		}
	}
	for link := range cells[2].Descendants() {
		if link.Type == html.ElementNode && link.Data == "a" && sitehtml.HasClass(link, "magnet") {
			row.Magnet = sitehtml.Attr(link, "href")
			break
		}
	}
	if len(cells) > 3 {
		row.Size = sitehtml.Size(sitehtml.Text(cells[3]))
	}
	if len(cells) > 4 {
		row.Uploaded = releaseAge(now, sitehtml.Text(cells[4]))
	}
	if len(cells) > 5 {
		row.Seeds = sitehtml.Count(sitehtml.Text(cells[5]))
	}
	return row
}

func releaseAge(now time.Time, raw string) time.Time {
	// EZTV combines days and hours or hours and minutes in the Released column.
	parts := strings.Fields(raw)
	if len(parts) == 2 && (strings.HasSuffix(parts[0], "d") && strings.HasSuffix(parts[1], "h") ||
		strings.HasSuffix(parts[0], "h") && strings.HasSuffix(parts[1], "m")) {
		if earlier := sitehtml.Age(now, parts[0]); !earlier.IsZero() {
			return sitehtml.Age(earlier, parts[1])
		}
	}
	return sitehtml.Age(now, raw)
}
