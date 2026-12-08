package indexers

import "time"

// Release is a source result. Its URLs may contain credentials.
type Release struct {
	IndexerID                                       int32
	Title, InfoHash, Magnet, TorrentURL, DetailsURL string
	SizeBytes                                       int64
	Seeders, Leechers                               int
	PublishedAt                                     time.Time
}
