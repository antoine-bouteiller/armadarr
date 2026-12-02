package qbittorrent

// Torrent is the part of a qBittorrent torrent that Armadarr reads. The sync endpoint sends
// partial objects, so every field keeps its previous value until a delta overwrites it.
type Torrent struct {
	Hash        string  `json:"-"`
	Name        string  `json:"name"`
	Category    string  `json:"category"`
	State       string  `json:"state"`
	Error       string  `json:"error"`
	ContentPath string  `json:"content_path"`
	Progress    float64 `json:"progress"`
	Size        int64   `json:"size"`
	AmountLeft  int64   `json:"amount_left"`
	DLSpeed     int64   `json:"dlspeed"`
	ETA         int64   `json:"eta"`
	AddedOn     int64   `json:"added_on"`
}

// Addition is one torrent to add. Set exactly one of Magnet and TorrentFile.
type Addition struct {
	Magnet      string
	TorrentFile []byte
	Category    string // "" for none
}
