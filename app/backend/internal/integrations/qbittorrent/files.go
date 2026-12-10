package qbittorrent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrUnsettled means the torrent is absent, is not in a settled state, or changed its save path
// while its files were read. The caller retries later.
var ErrUnsettled = errors.New("torrent is not settled at a stable save path")

// TorrentFile is one file of a torrent.
type TorrentFile struct {
	Name     string  `json:"name"` // relative to the save path, including any torrent folder
	Size     int64   `json:"size"`
	Priority int     `json:"priority"`
	Progress float64 `json:"progress"`
}

// TorrentFiles is a torrent's file list and the directory its names are relative to.
type TorrentFiles struct {
	SavePath string
	Files    []TorrentFile // empty for a torrent without metadata
}

// Files lists the files of one torrent. It reads the torrent's save path, then its files, then
// the save path again, and fails with ErrUnsettled unless both reads return the torrent in a
// state accepted by settled with the same save path. Unlike Sync, it takes no lock, so it may run
// during a Sync. The caller guarantees hash is a plain info-hash.
func (c *Client) Files(ctx context.Context, hash string, settled func(state string) bool) (TorrentFiles, error) {
	before, err := c.savePath(ctx, hash, settled)
	if err != nil {
		return TorrentFiles{}, err
	}

	var files []TorrentFile
	if err := c.getJSON(ctx, "torrents/files", url.Values{"hash": {hash}}, &files); err != nil {
		return TorrentFiles{}, err
	}

	if files == nil {
		return TorrentFiles{}, &Error{Reason: InvalidResponse, Err: errors.New("decode torrent files response")}
	}

	after, err := c.savePath(ctx, hash, settled)
	if err != nil {
		return TorrentFiles{}, err
	}

	if after != before {
		return TorrentFiles{}, &Error{Reason: InvalidResponse, Err: ErrUnsettled}
	}

	return TorrentFiles{SavePath: before, Files: files}, nil
}

// savePath reads the torrent's info and returns its save path when the response is for that
// torrent and its state is settled. qBittorrent answers a hybrid torrent with its current key
// whichever of its two keys was asked for, so the other key is accepted when the hybrid hashes
// prove it.
func (c *Client) savePath(ctx context.Context, hash string, settled func(state string) bool) (string, error) {
	var torrents []struct {
		Torrent
		SavePath string `json:"save_path"`
	}
	if err := c.getJSON(ctx, "torrents/info", url.Values{"hashes": {hash}}, &torrents); err != nil {
		return "", err
	}

	if len(torrents) != 1 {
		return "", &Error{Reason: InvalidResponse, Err: ErrUnsettled}
	}

	torrent := torrents[0].Torrent
	torrent.Hash = strings.ToLower(torrent.Hash)

	if torrent.Hash != hash && torrent.AlternateHash() != hash {
		return "", &Error{Reason: InvalidResponse, Err: errors.New("torrent info response is for another torrent")}
	}

	if !settled(torrent.State) {
		return "", &Error{Reason: InvalidResponse, Err: ErrUnsettled}
	}

	if torrents[0].SavePath == "" {
		return "", &Error{Reason: InvalidResponse, Err: errors.New("torrent info response has no save_path")}
	}

	return torrents[0].SavePath, nil
}

// getJSON decodes a 200 response that holds exactly one JSON value, at most maxBodyBytes.
func (c *Client) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	resp, err := c.do(ctx, request{method: http.MethodGet, path: path, query: query})
	if err != nil {
		return err
	}
	defer closeBody(resp)

	if resp.StatusCode != http.StatusOK {
		return unexpectedStatus(resp)
	}

	dec := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes))
	if err := dec.Decode(out); err != nil {
		return &Error{Reason: InvalidResponse, Err: errors.New("decode " + path + " response")}
	}

	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &Error{Reason: InvalidResponse, Err: errors.New("unexpected data after " + path + " response")}
	}

	return nil
}
