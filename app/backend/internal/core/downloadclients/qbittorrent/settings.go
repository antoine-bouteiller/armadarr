package qbittorrent

// Settings is the plain, stored configuration of one qBittorrent client.
type Settings struct {
	URL      string `json:"url"` // WebUI base URL
	Username string `json:"username,omitempty"`
}

// Secrets is the sealed configuration of one qBittorrent client.
type Secrets struct {
	Password string `json:"password"`
}
