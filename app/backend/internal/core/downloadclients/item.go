package downloadclients

import (
	"slices"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/activity"
)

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
	ID                string // stable per client: the torrent info-hash for qBittorrent
	AlternateID       string // other addressable hash of a hybrid torrent, when known
	Name              string
	Category          string // empty when none
	Status            Status
	Message           string  // client-reported error, empty when none
	Progress          float64 // 0..1
	SizeBytes         int64
	RemainingBytes    int64
	DownloadSpeed     int64         // bytes per second
	UploadSpeed       int64         // bytes per second
	ETA               time.Duration // 0 when the client reports none or infinity
	Seeders           int64         // in the swarm
	ConnectedSeeders  int64
	Leechers          int64 // in the swarm
	ConnectedLeechers int64
	ContentPath       string
	AddedAt           time.Time
	Link              *activity.Link // nil until the item is attributed to exact catalog coverage
}

func (item Item) clone() Item {
	if item.Link != nil {
		link := *item.Link
		link.EpisodeIDs = slices.Clone(link.EpisodeIDs)
		link.EffectiveEpisodeIDs = slices.Clone(link.EffectiveEpisodeIDs)
		item.Link = &link
	}
	return item
}

func sameTorrent(left, right Item) bool {
	return left.ID == right.ID && left.AddedAt.Equal(right.AddedAt) && left.Name == right.Name && left.Category == right.Category
}

func sameItem(left, right Item) bool {
	if !left.AddedAt.Equal(right.AddedAt) || (left.Link == nil) != (right.Link == nil) {
		return false
	}
	if left.Link != nil && (left.Link.MovieID != right.Link.MovieID || left.Link.SeriesID != right.Link.SeriesID ||
		left.Link.Origin != right.Link.Origin || left.Link.Imported != right.Link.Imported || !slices.Equal(left.Link.EpisodeIDs, right.Link.EpisodeIDs) ||
		!slices.Equal(left.Link.EffectiveEpisodeIDs, right.Link.EffectiveEpisodeIDs) || !left.Link.LinkedAt.Equal(right.Link.LinkedAt)) {
		return false
	}
	left.AddedAt, left.Link, right.Link = right.AddedAt, nil, nil
	return left == right
}
