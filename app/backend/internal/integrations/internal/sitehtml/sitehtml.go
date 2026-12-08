// Package sitehtml contains shared primitives for direct HTML indexer integrations.
package sitehtml

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

// PageURL appends a site route to the configured base, including a mirror's path prefix.
func PageURL(base *url.URL, route string) *url.URL {
	source := *base
	source.RawQuery, source.ForceQuery = "", false
	source.RawPath = strings.TrimRight(base.EscapedPath(), "/") + route
	source.Path, _ = url.PathUnescape(source.RawPath) // Only fixed routes and escaped terms.
	return &source
}

// SiteURL resolves a site-provided link without allowing a change of origin.
func SiteURL(base *url.URL, raw string) *url.URL {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	source, err := indexerhttp.URL(base.ResolveReference(ref).String())
	if err != nil || !sameOrigin(base, source) {
		return nil
	}
	return source
}

func sameOrigin(left, right *url.URL) bool {
	return left.Scheme == right.Scheme && strings.EqualFold(left.Host, right.Host)
}

// Read permits only same-origin redirects and keeps the application's redirect policy.
func Read(client *http.Client, req *http.Request, limit int64) ([]byte, error) {
	strict := *client
	strict.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if SiteURL(req.URL, next.URL.String()) == nil {
			return http.ErrUseLastResponse
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(next, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	return indexerhttp.Do(&strict, req, limit)
}

// Document reads and parses one bounded HTML page.
func Document(client *http.Client, req *http.Request) (*html.Node, error) {
	body, err := Read(client, req, indexerhttp.ListLimit)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
	}
	return doc, nil
}

// Attr returns the value of the named attribute or an empty string.
func Attr(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

// HasAttr reports whether the named attribute is present, even when empty.
func HasAttr(node *html.Node, key string) bool {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return true
		}
	}
	return false
}

// HasClass reports whether the element has the given class token.
func HasClass(node *html.Node, name string) bool {
	for class := range strings.FieldsSeq(Attr(node, "class")) {
		if class == name {
			return true
		}
	}
	return false
}

// Text returns the trimmed text of the subtree.
func Text(node *html.Node) string {
	var text strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(text.String())
}

// Cells returns the row’s immediate data cells in document order.
func Cells(row *html.Node) []*html.Node {
	var cells []*html.Node
	for cell := range row.ChildNodes() {
		if cell.Type == html.ElementNode && cell.Data == "td" {
			cells = append(cells, cell)
		}
	}
	return cells
}

// Count reads a site counter and returns -1 when unknown.
func Count(raw string) int {
	count, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""))
	if err != nil || count < 0 {
		return -1
	}
	return count
}
