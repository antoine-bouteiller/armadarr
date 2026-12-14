// Package qbittorrent adapts the qBittorrent WebAPI client to the download client driver.
package qbittorrent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/core/downloadclients"
	vendor "github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/qbittorrent"
)

// etaInfinity is the value qBittorrent reports when a torrent has no estimate.
const etaInfinity = 8640000

var itemID = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Driver opens qBittorrent sessions.
type Driver struct{}

var _ downloadclients.Driver = Driver{}

// Kind returns the qBittorrent driver kind.
func (Driver) Kind() downloadclients.Kind { return downloadclients.KindQbittorrent }

// Open decodes and validates settings and secrets and returns a session. It does no I/O.
func (Driver) Open(settings, secrets json.RawMessage) (downloadclients.Session, error) {
	var parsed Settings
	if err := json.Unmarshal(settings, &parsed); err != nil {
		return nil, errors.New("invalid qbittorrent settings")
	}

	var sec Secrets

	if len(secrets) > 0 {
		if err := json.Unmarshal(secrets, &sec); err != nil {
			return nil, errors.New("invalid qbittorrent secrets")
		}
	}

	c, err := vendor.New(vendor.Config{BaseURL: parsed.URL, Username: parsed.Username, Password: sec.Password})
	if err != nil {
		return nil, fmt.Errorf("invalid qbittorrent settings: %w", err)
	}

	return &session{client: c}, nil
}

type session struct{ client *vendor.Client }

func (s *session) Poll(ctx context.Context) ([]downloadclients.Item, error) {
	return toItems(s.client.Sync(ctx))
}

func toItems(torrents []vendor.Torrent, err error) ([]downloadclients.Item, error) {
	if err != nil {
		return nil, translate(err)
	}

	items := make([]downloadclients.Item, len(torrents))
	for i, t := range torrents {
		items[i] = toItem(t)
	}

	return items, nil
}

func (s *session) Pause(ctx context.Context, ids []string) error {
	if err := validateIDs(ids); err != nil {
		return err
	}

	return translate(s.client.Pause(ctx, ids))
}

func (s *session) Resume(ctx context.Context, ids []string) error {
	if err := validateIDs(ids); err != nil {
		return err
	}

	return translate(s.client.Resume(ctx, ids))
}

func (s *session) LiveItems(ctx context.Context, ids []string) ([]downloadclients.Item, error) {
	if err := validateIDs(ids); err != nil {
		return nil, err
	}
	return toItems(s.client.LiveTorrents(ctx, ids))
}

func (s *session) Files(ctx context.Context, id string) (downloadclients.Manifest, error) {
	if err := validateIDs([]string{id}); err != nil {
		return downloadclients.Manifest{}, err
	}

	listing, err := s.client.Files(ctx, id, func(state string) bool { return toStatus(state) == downloadclients.Completed })
	if err != nil {
		return downloadclients.Manifest{}, translate(err)
	}

	manifest := downloadclients.Manifest{SavePath: listing.SavePath, Files: make([]downloadclients.ManifestFile, len(listing.Files))}
	for i, file := range listing.Files {
		manifest.Files[i] = downloadclients.ManifestFile{Name: file.Name, Size: file.Size, Priority: file.Priority, Progress: file.Progress}
	}

	return manifest, nil
}

func (s *session) Delete(ctx context.Context, ids []string, deleteFiles bool) error {
	if err := validateIDs(ids); err != nil {
		return err
	}

	return translate(s.client.Delete(ctx, ids, deleteFiles))
}

func (s *session) Add(ctx context.Context, a downloadclients.Addition) error {
	return translate(s.client.Add(ctx, vendor.Addition{
		Magnet:      a.Magnet,
		TorrentFile: a.TorrentFile,
		Category:    a.Category,
	}))
}

func (s *session) Categories(ctx context.Context) ([]string, error) {
	names, err := s.client.Categories(ctx)
	if err != nil {
		return nil, translate(err)
	}

	return names, nil
}

// validateIDs rejects an empty list and any id that is not a lowercase 40-character info-hash,
// because qBittorrent reads "|" as a separator and "all" as every torrent.
func validateIDs(ids []string) error {
	if len(ids) == 0 {
		return downloadclients.ErrInvalidItemID
	}

	for _, id := range ids {
		if !itemID.MatchString(id) {
			return downloadclients.ErrInvalidItemID
		}
	}

	return nil
}

func toItem(torrent vendor.Torrent) downloadclients.Item {
	var eta time.Duration
	if torrent.ETA > 0 && torrent.ETA != etaInfinity && torrent.ETA <= math.MaxInt64/int64(time.Second) {
		eta = time.Duration(torrent.ETA) * time.Second
	}

	return downloadclients.Item{
		ID:                torrent.Hash,
		AlternateID:       torrent.AlternateHash(),
		Name:              torrent.Name,
		Category:          torrent.Category,
		Status:            toStatus(torrent.State),
		Message:           torrent.Error,
		Progress:          torrent.Progress,
		SizeBytes:         torrent.Size,
		RemainingBytes:    torrent.AmountLeft,
		DownloadSpeed:     torrent.DLSpeed,
		UploadSpeed:       torrent.UpSpeed,
		ETA:               eta,
		Seeders:           torrent.NumComplete,
		ConnectedSeeders:  torrent.NumSeeds,
		Leechers:          torrent.NumIncomplete,
		ConnectedLeechers: torrent.NumLeechs,
		ContentPath:       torrent.ContentPath,
		AddedAt:           time.Unix(torrent.AddedOn, 0),
	}
}

func toStatus(state string) downloadclients.Status {
	switch state {
	case "downloading", "forcedDL", "metaDL", "forcedMetaDL":
		return downloadclients.Downloading
	case "stalledDL":
		return downloadclients.Stalled
	case "queuedDL":
		return downloadclients.Queued
	case "pausedDL", "stoppedDL":
		return downloadclients.Paused
	case "checkingDL", "checkingUP", "checkingResumeData", "allocating", "moving":
		return downloadclients.Checking
	case "uploading", "forcedUP", "stalledUP", "queuedUP", "pausedUP", "stoppedUP":
		return downloadclients.Completed
	case "error", "missingFiles":
		return downloadclients.Failed
	default:
		return downloadclients.Unknown
	}
}

// translate maps a vendor failure to a domain error. The vendor error text carries no URL,
// body or password, so it is kept as the cause.
func translate(err error) error {
	if err == nil {
		return nil
	}

	var vendorErr *vendor.Error
	if !errors.As(err, &vendorErr) {
		return &downloadclients.Error{Reason: downloadclients.Unreachable, Err: err}
	}

	if errors.Is(vendorErr, vendor.ErrUnconfirmedAdd) {
		return &downloadclients.Error{Reason: downloadclients.Rejected, Err: downloadclients.ErrUnconfirmedAdd}
	}

	var reason downloadclients.ErrorReason

	switch vendorErr.Reason {
	case vendor.Unreachable:
		reason = downloadclients.Unreachable
	case vendor.Unauthorized:
		reason = downloadclients.Unauthorized
	case vendor.Rejected:
		reason = downloadclients.Rejected
	case vendor.InvalidResponse:
		reason = downloadclients.InvalidResponse
	default:
		reason = downloadclients.InvalidResponse
	}

	return &downloadclients.Error{Reason: reason, Err: vendorErr}
}
