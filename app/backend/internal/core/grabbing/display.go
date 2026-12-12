package grabbing

import (
	"net/url"
	"strings"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/indexers"
)

// DisplayNames returns release and indexer names safe to show or persist.
func (offer *Offer) DisplayNames() (title, indexer string) {
	private := sourceSecrets(offer.Release)
	return safeName(offer.Release.Title, "Redacted release title", private), safeName(offer.IndexerName, "Redacted indexer name", private)
}

// AlsoListedByNames returns the other indexers' names, safe to show.
func (offer *Offer) AlsoListedByNames() []string {
	private := sourceSecrets(offer.Release)
	names := make([]string, len(offer.AlsoListedBy))
	for i, name := range offer.AlsoListedBy {
		names[i] = safeName(name, "Redacted indexer name", private)
	}
	return names
}

func safeName(name, redacted string, private []string) string {
	lower := strings.ToLower(name)
	for _, marker := range []string{"://", "http:", "https:", "magnet:", "passkey=", "passkey:", "apikey=", "api_key="} {
		if strings.Contains(lower, marker) {
			return redacted
		}
	}
	for _, secret := range private {
		if secret != "" && strings.Contains(name, secret) {
			return redacted
		}
	}
	return name
}

func sourceSecrets(release indexers.Release) []string {
	secrets := []string{release.InfoHash}
	for _, source := range []string{release.TorrentURL, release.DetailsURL, release.Magnet} {
		link, err := url.Parse(source)
		if err != nil {
			continue
		}
		if link.User != nil {
			password, _ := link.User.Password()
			secrets = append(secrets, link.User.Username(), password)
		}
		for key, values := range link.Query() {
			switch strings.ToLower(key) {
			case "apikey", "api_key", "passkey", "pass_key", "token", "auth", "authkey", "key", "secret", "password", "torrent_pass", "rsskey":
				secrets = append(secrets, values...)
			}
		}
		for segment := range strings.SplitSeq(link.Path, "/") {
			if len(segment) >= 24 { // private trackers can place credentials in the path
				secrets = append(secrets, segment)
			}
		}
	}
	return secrets
}
