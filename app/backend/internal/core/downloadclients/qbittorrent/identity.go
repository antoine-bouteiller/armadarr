package qbittorrent

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // BitTorrent v1 identity is a SHA-1 digest.
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	vendor "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

// ErrUnconfirmedAdd requires a fresh queue observation before retrying.
var ErrUnconfirmedAdd = downloadclients.ErrUnconfirmedAdd

var errIdentity = errors.New("cannot identify torrent")

// AddIdentified prefers the client's receipt. Legacy builds don't return an ID;
// their libtorrent version selects the queue key when the torrent has both hashes.
func (s *session) AddIdentified(ctx context.Context, addition downloadclients.Addition) (string, error) {
	ids, err := TorrentIDs(addition)
	if err != nil {
		return "", downloadclients.ErrInvalidAddition
	}
	key, err := s.client.AddIdentified(ctx, vendor.Addition{Magnet: addition.Magnet, TorrentFile: addition.TorrentFile, Category: addition.Category})
	if err != nil || key != "" {
		return key, translate(err)
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	receiptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	major, err := s.client.LibtorrentMajor(receiptCtx)
	if err != nil {
		// The write already succeeded. Even an unauthorized build-info read
		// is not a definite refusal of that write.
		return "", &downloadclients.Error{Reason: downloadclients.InvalidResponse, Err: ErrUnconfirmedAdd}
	}
	if major == 1 {
		return ids[1], nil
	}
	return ids[0], nil
}

// TorrentIDs returns the possible queue keys: truncated v2 first, then v1 if present.
func TorrentIDs(source downloadclients.Addition) ([]string, error) {
	if source.Magnet != "" && len(source.TorrentFile) == 0 {
		return magnetID(source.Magnet)
	}
	raw := source.TorrentFile
	if source.Magnet != "" || len(raw) < 2 || len(raw) > 8<<20 || raw[0] != 'd' {
		return nil, errIdentity
	}
	cursor := bencode{data: raw, pos: 1}
	var info []byte
	var metaV2, pieces bool
	for cursor.pos < len(raw) && raw[cursor.pos] != 'e' {
		key, ok := cursor.str()
		if !ok {
			return nil, errIdentity
		}
		start := cursor.pos
		if string(key) != "info" {
			if !cursor.skip(0) {
				return nil, errIdentity
			}
			continue
		}
		if info != nil || cursor.pos >= len(raw) || raw[cursor.pos] != 'd' {
			return nil, errIdentity
		}
		cursor.pos++
		for cursor.pos < len(raw) && raw[cursor.pos] != 'e' {
			field, valid := cursor.str()
			value := cursor.pos
			if !valid || !cursor.skip(0) {
				return nil, errIdentity
			}
			if string(field) == "pieces" {
				pieces = true
			}
			if string(field) == "meta version" {
				if string(raw[value:cursor.pos]) != "i2e" {
					return nil, errIdentity
				}
				metaV2 = true
			}
		}
		if !cursor.end() {
			return nil, errIdentity
		}
		info = raw[start:cursor.pos]
	}
	if !cursor.end() || cursor.pos != len(raw) || info == nil {
		return nil, errIdentity
	}
	var ids []string
	if metaV2 {
		h := sha256.Sum256(info)
		ids = append(ids, hex.EncodeToString(h[:20]))
	}
	if !metaV2 || pieces {
		h := sha1.Sum(info) //nolint:gosec // BitTorrent v1 uses SHA-1 over the exact bencoded info bytes.
		ids = append(ids, hex.EncodeToString(h[:]))
	}
	return ids, nil
}

func magnetID(raw string) ([]string, error) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "magnet") {
		return nil, errIdentity
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errIdentity
	}
	var v1Digest, v2Digest string
	for _, topic := range q["xt"] {
		topic = strings.ToLower(topic)
		switch {
		case strings.HasPrefix(topic, "urn:btmh:1220"):
			digest := strings.TrimPrefix(topic, "urn:btmh:1220")
			if _, err := hex.DecodeString(digest); err != nil || len(digest) != 64 {
				return nil, errIdentity
			}
			v2Digest = digest[:40]
		case strings.HasPrefix(topic, "urn:btih:"):
			digest := strings.TrimPrefix(topic, "urn:btih:")
			if len(digest) == 32 {
				b, err := base32.StdEncoding.DecodeString(strings.ToUpper(digest))
				if err != nil {
					return nil, errIdentity
				}
				digest = hex.EncodeToString(b)
			}
			if _, err := hex.DecodeString(digest); err != nil || len(digest) != 40 {
				return nil, errIdentity
			}
			v1Digest = digest
		}
	}
	// Preserve both addressable keys; the payload does not determine a hybrid's queue key.
	if v2Digest != "" {
		if v1Digest != "" {
			return []string{v2Digest, v1Digest}, nil
		}
		return []string{v2Digest}, nil
	}
	if v1Digest != "" {
		return []string{v1Digest}, nil
	}
	return nil, errIdentity
}

// A second hash proves an alias only when the advertised pair includes the queue key.
// Sync may omit a hash or use all zeros for an absent version.
type bencode struct {
	data []byte
	pos  int
}

func (b *bencode) end() bool {
	if b.pos == len(b.data) || b.data[b.pos] != 'e' {
		return false
	}
	b.pos++
	return true
}

func (b *bencode) str() ([]byte, bool) {
	start := b.pos
	for b.pos < len(b.data) && b.data[b.pos] >= '0' && b.data[b.pos] <= '9' {
		b.pos++
	}
	if b.pos == start || b.pos == len(b.data) || b.data[b.pos] != ':' {
		return nil, false
	}
	length, err := strconv.Atoi(string(b.data[start:b.pos]))
	b.pos++
	if err != nil || length > len(b.data)-b.pos {
		return nil, false
	}
	v := b.data[b.pos : b.pos+length]
	b.pos += length
	return v, true
}

func (b *bencode) skip(depth int) bool {
	if depth > 128 || b.pos >= len(b.data) {
		return false
	}
	switch b.data[b.pos] {
	case 'i':
		b.pos++
		e := bytes.IndexByte(b.data[b.pos:], 'e')
		if e < 0 {
			return false
		}
		_, err := strconv.ParseInt(string(b.data[b.pos:b.pos+e]), 10, 64)
		b.pos += e + 1
		return err == nil
	case 'l', 'd':
		dict := b.data[b.pos] == 'd'
		b.pos++
		for !b.end() {
			if dict {
				if _, ok := b.str(); !ok {
					return false
				}
			}
			if !b.skip(depth + 1) {
				return false
			}
		}
		return true
	default:
		_, ok := b.str()
		return ok
	}
}
