package qbittorrent

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ErrUnconfirmedAdd is a response that can mean the torrent already exists.
var ErrUnconfirmedAdd = errors.New("torrent addition not confirmed")

// apiVersion is a WebAPI version such as 2.11.0.
type apiVersion struct{ major, minor int }

// stopsAndStarts reports whether the version renamed pause and resume to stop and start
// (WebAPI 2.11.0, qBittorrent 5.0).
func (v apiVersion) stopsAndStarts() bool { return v.major > 2 || (v.major == 2 && v.minor >= 11) }

func parseVersion(s string) (apiVersion, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) < 2 {
		return apiVersion{}, errors.New("malformed WebAPI version")
	}

	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])

	if err1 != nil || err2 != nil || major < 0 || minor < 0 {
		return apiVersion{}, errors.New("malformed WebAPI version")
	}

	return apiVersion{major, minor}, nil
}

// webAPIVersion reads the version once per client and keeps it. A failure is not cached.
func (c *Client) webAPIVersion(ctx context.Context) (apiVersion, error) {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()

	if c.version != nil {
		return *c.version, nil
	}

	text, err := c.text(ctx, request{method: http.MethodGet, path: "app/webapiVersion"})
	if err != nil {
		return apiVersion{}, err
	}

	version, err := parseVersion(text)
	if err != nil {
		return apiVersion{}, &Error{Reason: InvalidResponse, Err: err}
	}

	c.version = &version

	return version, nil
}

// Pause stops the torrents named by hashes. The caller guarantees each one is a plain info-hash:
// qBittorrent reads "|" as a separator and "all" as every torrent.
func (c *Client) Pause(ctx context.Context, hashes []string) error {
	version, err := c.webAPIVersion(ctx)
	if err != nil {
		return err
	}

	path := "torrents/pause"
	if version.stopsAndStarts() {
		path = "torrents/stop"
	}

	return c.postHashes(ctx, path, hashes, nil)
}

// Resume starts the torrents named by hashes, under the same caller guarantee as Pause.
func (c *Client) Resume(ctx context.Context, hashes []string) error {
	version, err := c.webAPIVersion(ctx)
	if err != nil {
		return err
	}

	path := "torrents/resume"
	if version.stopsAndStarts() {
		path = "torrents/start"
	}

	return c.postHashes(ctx, path, hashes, nil)
}

// LiveTorrents checks the server directly rather than trusting the cached sync view.
func (c *Client) LiveTorrents(ctx context.Context, hashes []string) ([]Torrent, error) {
	// 64 URL-encoded hashes fit below a 4 KiB proxy request-line limit.
	var live []Torrent
	for batch := range slices.Chunk(hashes, 64) {
		torrents, err := c.liveTorrents(ctx, batch)
		if err != nil {
			return nil, err
		}
		live = append(live, torrents...)
	}
	return live, nil
}

func (c *Client) liveTorrents(ctx context.Context, hashes []string) ([]Torrent, error) {
	resp, err := c.do(ctx, request{method: http.MethodGet, path: "torrents/info", query: url.Values{"hashes": {strings.Join(hashes, "|")}}})
	if err != nil {
		return nil, err
	}
	defer closeBody(resp)
	if resp.StatusCode != http.StatusOK {
		return nil, unexpectedStatus(resp)
	}
	var torrents []Torrent
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes))
	if err := dec.Decode(&torrents); err != nil || torrents == nil {
		return nil, &Error{Reason: InvalidResponse, Err: errors.New("decode torrent info response")}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, &Error{Reason: InvalidResponse, Err: errors.New("unexpected data after torrent info response")}
	}
	for i, torrent := range torrents {
		if !isDigest(torrent.Hash, 40) {
			return nil, &Error{Reason: InvalidResponse, Err: errors.New("torrent info response has no valid hash")}
		}
		torrents[i].Hash = strings.ToLower(torrent.Hash)
	}
	return torrents, nil
}

// Delete removes the torrents named by hashes, and their files when deleteFiles is set, under
// the same caller guarantee as Pause.
func (c *Client) Delete(ctx context.Context, hashes []string, deleteFiles bool) error {
	return c.postHashes(ctx, "torrents/delete", hashes, url.Values{"deleteFiles": {strconv.FormatBool(deleteFiles)}})
}

func (c *Client) postHashes(ctx context.Context, path string, hashes []string, extra url.Values) error {
	form := url.Values{"hashes": {strings.Join(hashes, "|")}}
	for k, v := range extra {
		form[k] = v
	}

	_, err := c.text(ctx, request{
		method:      http.MethodPost,
		path:        path,
		body:        []byte(form.Encode()),
		contentType: "application/x-www-form-urlencoded",
	})

	return err
}

// Add sends one torrent, as a magnet link or as the bytes of a .torrent file.
func (c *Client) Add(ctx context.Context, addition Addition) error {
	_, err := c.add(ctx, addition, false)
	return err
}

// AddIdentified requests one torrent. A legacy acknowledgement has no returned ID.
func (c *Client) AddIdentified(ctx context.Context, addition Addition) (string, error) {
	return c.add(ctx, addition, true)
}

func (c *Client) add(ctx context.Context, addition Addition, identified bool) (string, error) {
	var buf bytes.Buffer

	writer := multipart.NewWriter(&buf)

	if addition.Magnet != "" {
		if err := writer.WriteField("urls", addition.Magnet); err != nil {
			return "", &Error{Reason: Unreachable, Err: errors.New("encode request")}
		}
	} else {
		part, err := writer.CreateFormFile("torrents", "upload.torrent")
		if err != nil {
			return "", &Error{Reason: Unreachable, Err: errors.New("encode request")}
		}

		if _, err := part.Write(addition.TorrentFile); err != nil {
			return "", &Error{Reason: Unreachable, Err: errors.New("encode request")}
		}
	}

	if addition.Category != "" {
		if err := writer.WriteField("category", addition.Category); err != nil {
			return "", &Error{Reason: Unreachable, Err: errors.New("encode request")}
		}
	}

	if err := writer.Close(); err != nil {
		return "", &Error{Reason: Unreachable, Err: errors.New("encode request")}
	}

	resp, err := c.do(ctx, request{
		method:      http.MethodPost,
		path:        "torrents/add",
		body:        buf.Bytes(),
		contentType: writer.FormDataContentType(),
	})
	if err != nil {
		return "", err
	}
	defer closeBody(resp)

	switch resp.StatusCode {
	case http.StatusConflict:
		return "", &Error{Reason: Rejected, Err: ErrUnconfirmedAdd}
	case http.StatusUnsupportedMediaType:
		return "", &Error{Reason: Rejected, Err: fmt.Errorf("torrent refused with status %d", resp.StatusCode)}
	case http.StatusOK, http.StatusAccepted:
		// Before WebAPI 2.14.0 a refusal is a 200 whose body is "Fails.".
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxDrainBytes+1))
		if err != nil {
			return "", &Error{Reason: Unreachable, Err: unwrapURL(err)}
		}
		text := strings.TrimSpace(string(body))
		if text == "Fails." {
			return "", &Error{Reason: Rejected, Err: ErrUnconfirmedAdd}
		}
		if !identified || resp.StatusCode == http.StatusOK && text == "Ok." {
			return "", nil
		}
		var receipt struct {
			IDs []string `json:"added_torrent_ids"`
		}
		if len(body) > maxDrainBytes || json.Unmarshal(body, &receipt) != nil || len(receipt.IDs) != 1 || len(receipt.IDs[0]) != 40 {
			return "", &Error{Reason: Rejected, Err: ErrUnconfirmedAdd}
		}
		if _, err := hex.DecodeString(receipt.IDs[0]); err != nil {
			return "", &Error{Reason: Rejected, Err: ErrUnconfirmedAdd}
		}
		return strings.ToLower(receipt.IDs[0]), nil
	default:
		return "", unexpectedStatus(resp)
	}
}

// LibtorrentMajor resolves the address convention of a legacy hybrid add.
func (c *Client) LibtorrentMajor(ctx context.Context) (int, error) {
	text, err := c.text(ctx, request{method: http.MethodGet, path: "app/buildInfo"})
	if err != nil {
		return 0, err
	}
	var build struct {
		Libtorrent string `json:"libtorrent"`
	}
	if json.Unmarshal([]byte(text), &build) == nil {
		version, err := parseVersion(build.Libtorrent)
		if err == nil && (version.major == 1 || version.major == 2) {
			return version.major, nil
		}
	}
	return 0, &Error{Reason: InvalidResponse, Err: errors.New("unknown libtorrent build")}
}

// Categories returns the category names, sorted.
func (c *Client) Categories(ctx context.Context) ([]string, error) {
	text, err := c.text(ctx, request{method: http.MethodGet, path: "torrents/categories"})
	if err != nil {
		return nil, err
	}

	var byName map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &byName); err != nil {
		return nil, &Error{Reason: InvalidResponse, Err: errors.New("decode categories response")}
	}

	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}

	slices.Sort(names)

	return names, nil
}
