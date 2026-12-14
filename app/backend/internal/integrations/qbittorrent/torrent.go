package qbittorrent

import (
	"encoding/hex"
	"strings"
)

// Torrent is the part of a qBittorrent torrent that Armadarr reads. The sync endpoint sends
// partial objects, so every field keeps its previous value until a delta overwrites it.
type Torrent struct {
	Hash          string  `json:"hash"`
	InfoHashV1    string  `json:"infohash_v1"`
	InfoHashV2    string  `json:"infohash_v2"`
	Name          string  `json:"name"`
	Category      string  `json:"category"`
	State         string  `json:"state"`
	Error         string  `json:"error"`
	ContentPath   string  `json:"content_path"`
	Progress      float64 `json:"progress"`
	Size          int64   `json:"size"`
	AmountLeft    int64   `json:"amount_left"`
	DLSpeed       int64   `json:"dlspeed"`
	UpSpeed       int64   `json:"upspeed"`
	ETA           int64   `json:"eta"`
	AddedOn       int64   `json:"added_on"`
	NumComplete   int64   `json:"num_complete"`
	NumSeeds      int64   `json:"num_seeds"`
	NumIncomplete int64   `json:"num_incomplete"`
	NumLeechs     int64   `json:"num_leechs"`
}

// Addition is one torrent to add. Set exactly one of Magnet and TorrentFile.
type Addition struct {
	Magnet      string
	TorrentFile []byte
	Category    string // "" for none
}

// AlternateHash returns the other queue key only when both hybrid hashes agree with Hash.
func (torrent Torrent) AlternateHash() string {
	v1Hash, v2Hash := torrent.InfoHashV1, torrent.InfoHashV2
	if !isDigest(v2Hash, 64) || !isDigest(v1Hash, 40) {
		return ""
	}
	v1Hash, v2Hash = strings.ToLower(v1Hash), strings.ToLower(v2Hash[:40])
	switch {
	case v1Hash == v2Hash:
		return ""
	case torrent.Hash == v1Hash:
		return v2Hash
	case torrent.Hash == v2Hash:
		return v1Hash
	default:
		return ""
	}
}

func isDigest(text string, length int) bool {
	if len(text) != length || strings.Trim(text, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(text)
	return err == nil
}
