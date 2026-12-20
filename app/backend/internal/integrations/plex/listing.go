package plex

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

const (
	listOperation  = "list items"
	containerStart = "X-Plex-Container-Start"
	containerSize  = "X-Plex-Container-Size"
	containerTotal = "X-Plex-Container-Total-Size"
)

// ListItems delivers each item before reading the rest of its page. It stops at
// the first HTTP, decoding, or callback error and returns that error.
func (c *Client) ListItems(ctx context.Context, clientID, serverToken, sectionID string, yield func(Item) error) error {
	path := sectionPath(sectionID) + "/all"
	query := url.Values{"includeGuids": {"1"}, containerSize: {"100"}}
	for start := 0; ; {
		query.Set(containerStart, strconv.Itoa(start))
		page, err := c.listPage(ctx, clientID, serverToken, path, query, yield)
		if err != nil {
			return err
		}
		if page.offset != nil && *page.offset != start {
			return fmt.Errorf("plex: %s: unexpected page offset", listOperation)
		}
		if page.total == nil || page.count >= *page.total-start {
			return nil
		}
		if page.count == 0 {
			return fmt.Errorf("plex: %s: pagination made no progress", listOperation)
		}
		start += page.count
	}
}

type listingPage struct {
	offset, total *int
	count         int
}

func (c *Client) listPage(ctx context.Context, clientID, token, path string, query url.Values, yield func(Item) error) (listingPage, error) {
	resp, err := c.request(ctx, listOperation, http.MethodGet, path, clientID, token, query)
	if err != nil {
		return listingPage{}, err
	}
	defer resp.Body.Close()

	var callbackErr error
	page, err := decodeListing(resp.Body, func(item Item) error {
		callbackErr = yield(item)
		return callbackErr
	})
	if callbackErr != nil {
		return listingPage{}, callbackErr
	}
	if err != nil {
		return listingPage{}, safeError(listOperation, "invalid JSON response", err)
	}
	if page.offset, err = pagingValue(page.offset, resp.Header.Get(containerStart)); err != nil {
		return listingPage{}, err
	}
	page.total, err = pagingValue(page.total, resp.Header.Get(containerTotal))
	return page, err
}

func pagingValue(body *int, header string) (*int, error) {
	if body == nil && header != "" {
		n, err := strconv.Atoi(header)
		if err != nil {
			return nil, fmt.Errorf("plex: %s: invalid pagination metadata", listOperation)
		}
		body = &n
	}
	if body != nil && *body < 0 {
		return nil, fmt.Errorf("plex: %s: invalid pagination metadata", listOperation)
	}
	return body, nil
}

func decodeListing(body io.Reader, yield func(Item) error) (listingPage, error) {
	decoder := jsontext.NewDecoder(body)
	var page listingPage
	var found bool
	err := readObject(decoder, func(field string) error {
		if field != "MediaContainer" {
			return decoder.SkipValue()
		}
		found = true
		return readObject(decoder, func(field string) error {
			switch field {
			case "offset":
				return json.UnmarshalDecode(decoder, &page.offset)
			case "totalSize":
				return json.UnmarshalDecode(decoder, &page.total)
			case "Metadata":
				if decoder.PeekKind() == 'n' {
					return decoder.SkipValue()
				}
				if err := readDelimiter(decoder, '['); err != nil {
					return err
				}
				for decoder.PeekKind() != ']' {
					var item Item
					if err := json.UnmarshalDecode(decoder, &item); err != nil {
						return err
					}
					page.count++
					if err := yield(item); err != nil {
						return err
					}
				}
				return readDelimiter(decoder, ']')
			default:
				return decoder.SkipValue()
			}
		})
	})
	if err == nil && !found {
		err = errors.New("missing media container")
	}
	return page, err
}

func readObject(decoder *jsontext.Decoder, visit func(string) error) error {
	if err := readDelimiter(decoder, '{'); err != nil {
		return err
	}
	for decoder.PeekKind() != '}' {
		name, err := decoder.ReadToken()
		if err != nil {
			return err
		}
		if err := visit(name.String()); err != nil {
			return err
		}
	}
	return readDelimiter(decoder, '}')
}

func readDelimiter(decoder *jsontext.Decoder, want jsontext.Kind) error {
	token, err := decoder.ReadToken()
	if err != nil {
		return err
	}
	if token.Kind() != want {
		return errors.New("unexpected JSON token")
	}
	return nil
}
