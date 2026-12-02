package qbittorrent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func decodeTorrentUpdates(data json.RawMessage, previous map[string]Torrent) (map[string]Torrent, error) {
	if len(data) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("torrents is not an object")
	}
	updates := map[string]Torrent{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		hash, _ := key.(string)
		t := previous[hash]
		if err := dec.Decode(&t); err != nil {
			return nil, err
		}
		updates[hash] = t
	}
	return updates, nil
}

type syncResponse struct {
	RID        int             `json:"rid"`
	FullUpdate bool            `json:"full_update"`
	Torrents   json.RawMessage `json:"torrents"`
	Removed    []string        `json:"torrents_removed"`
}

// Sync requests the changes since the previous call and returns every torrent the client
// holds, sorted by hash. Any failure forgets the cursor and the stored torrents, so the next
// call receives a full update.
func (c *Client) Sync(ctx context.Context) ([]Torrent, error) {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()

	torrents, rid, err := c.fetchSync(ctx)
	if err != nil {
		c.rid, c.torrents = 0, nil

		return nil, err
	}

	c.rid, c.torrents = rid, torrents

	out := make([]Torrent, 0, len(torrents))

	for hash, t := range torrents {
		t.Hash = hash
		out = append(out, t)
	}

	slices.SortFunc(out, func(a, b Torrent) int { return strings.Compare(a.Hash, b.Hash) })

	return out, nil
}

func (c *Client) fetchSync(ctx context.Context) (map[string]Torrent, int, error) {
	resp, err := c.do(ctx, request{
		method: http.MethodGet,
		path:   "sync/maindata",
		query:  url.Values{"rid": {strconv.Itoa(c.rid)}},
	})
	if err != nil {
		return nil, 0, err
	}
	defer closeBody(resp)

	if resp.StatusCode != http.StatusOK {
		return nil, 0, unexpectedStatus(resp)
	}

	var body syncResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&body); err != nil {
		return nil, 0, &Error{Reason: InvalidResponse, Err: fmt.Errorf("decode sync response: %w", unwrapURL(err))}
	}

	previous := c.torrents
	if body.FullUpdate {
		previous = nil
	}
	updates, err := decodeTorrentUpdates(body.Torrents, previous)
	if err != nil {
		return nil, 0, &Error{Reason: InvalidResponse, Err: fmt.Errorf("decode torrent updates: %w", err)}
	}
	if body.FullUpdate {
		return updates, body.RID, nil
	}
	if previous == nil {
		previous = updates
	} else {
		for hash, t := range updates {
			previous[hash] = t
		}
	}
	for _, hash := range body.Removed {
		delete(previous, hash)
	}
	return previous, body.RID, nil
}
