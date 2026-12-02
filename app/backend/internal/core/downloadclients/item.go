package downloadclients

import "time"

// Status is a download's normalized state.
type Status int

// Normalized download statuses.
const (
	Unknown Status = iota
	Queued
	Downloading
	Stalled
	Paused
	Checking
	Completed
	Failed
)

// Item describes one download in a client's queue.
type Item struct {
	ID             string // stable per client: the torrent info-hash for qBittorrent
	Name           string
	Category       string // empty when none
	Status         Status
	Message        string  // client-reported error, empty when none
	Progress       float64 // 0..1
	SizeBytes      int64
	RemainingBytes int64
	DownloadSpeed  int64         // bytes per second
	ETA            time.Duration // 0 when the client reports none or infinity
	ContentPath    string
	AddedAt        time.Time
}
